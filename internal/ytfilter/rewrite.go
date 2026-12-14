package ytfilter

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// All of YouTube's page structure (selectors, page types) lives in these two
// files, so a YouTube redesign only needs changes there.
var (
	//go:embed assets/filter.css
	filterCSS string
	//go:embed assets/filter.js
	filterJS string
)

// rulesPlaceholder is replaced in filter.js by the JSON list of rules.
const rulesPlaceholder = "/*OT_RULES*/[]"

var (
	cspNonceRe  = regexp.MustCompile(`'nonce-([A-Za-z0-9+/=_-]+)'`)
	htmlNonceRe = regexp.MustCompile(`<script[^>]*\snonce="([A-Za-z0-9+/=_-]+)"`)
	headTagRe   = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
	htmlTagRe   = regexp.MustCompile(`(?i)<html(\s[^>]*)?>`)
)

// scriptNonce finds the nonce YouTube's Content-Security-Policy expects on
// scripts: from the header first, else from YouTube's own script tags.
func scriptNonce(h http.Header, body []byte) string {
	for _, v := range h.Values("Content-Security-Policy") {
		if !strings.Contains(v, "script-src") {
			continue
		}
		if m := cspNonceRe.FindStringSubmatch(v); m != nil {
			return m[1]
		}
	}
	if m := htmlNonceRe.FindSubmatch(body); m != nil {
		return string(m[1])
	}
	return ""
}

// injection builds the <style> and <script> added to every YouTube page.
func injection(nonce string, rules []string) []byte {
	rj, _ := json.Marshal(nonNil(rules))
	js := strings.Replace(filterJS, rulesPlaceholder, string(rj), 1)
	var b bytes.Buffer
	b.WriteString(`<style id="open-turkey-yt">`)
	b.WriteString(filterCSS)
	b.WriteString(`</style><script id="open-turkey-yt-js"`)
	if nonce != "" {
		b.WriteString(` nonce="` + nonce + `"`)
	}
	b.WriteString(`>`)
	b.WriteString(js)
	b.WriteString(`</script>`)
	return b.Bytes()
}

// injectHTML inserts the filter right after <head> (so it runs before any of
// YouTube's scripts), or after <html>, or at the very start.
func injectHTML(body []byte, h http.Header, rules []string) []byte {
	inj := injection(scriptNonce(h, body), rules)
	at := 0
	if loc := headTagRe.FindIndex(body); loc != nil {
		at = loc[1]
	} else if loc := htmlTagRe.FindIndex(body); loc != nil {
		at = loc[1]
	}
	out := make([]byte, 0, len(body)+len(inj))
	out = append(out, body[:at]...)
	out = append(out, inj...)
	return append(out, body[at:]...)
}

// ---------------------------------------------------------------------------
// Autoplay: with the "related" rule, the data that lets the player jump to a
// suggested video is removed, both from the watch page's embedded data
// (ytInitialData) and from /youtubei/v1/next responses (in-app navigation).
// Playlists the user picked keep their autoplay; YouTube's own "Mix"
// playlists (IDs starting with RD) are recommendations, so their queue is
// removed too.
// ---------------------------------------------------------------------------

// listKind classifies the playlist a watch page plays.
type listKind int

const (
	noList   listKind = iota
	userList          // a playlist the user chose: keep autoplay
	mixList           // a YouTube Mix (RD…): algorithmic, strip its queue
)

func kindOfList(id string) listKind {
	switch {
	case id == "":
		return noList
	case strings.HasPrefix(id, "RD"):
		return mixList
	}
	return userList
}

// stripWatchNext removes suggestions and autoplay data from a /next response
// (or ytInitialData) decoded as JSON. Returns true if anything changed.
func stripWatchNext(v map[string]any, list listKind) bool {
	changed := false
	del := func(m map[string]any, key string) {
		if m == nil {
			return
		}
		if _, ok := m[key]; ok {
			delete(m, key)
			changed = true
		}
	}
	twoCol := dig(v, "contents", "twoColumnWatchNextResults")
	del(twoCol, "secondaryResults")
	overlay := dig(v, "playerOverlays", "playerOverlayRenderer")
	del(overlay, "endScreen")
	if list != userList {
		del(twoCol, "autoplay")
		del(overlay, "autoplay")
	}
	if list == mixList {
		del(twoCol, "playlist")
	}
	// Continuations of the suggestions list (scrolling the sidebar).
	if eps, ok := v["onResponseReceivedEndpoints"].([]any); ok {
		for _, ep := range eps {
			act := dig(asMap(ep), "appendContinuationItemsAction")
			if act == nil {
				act = dig(asMap(ep), "reloadContinuationItemsCommand")
			}
			if act == nil {
				continue
			}
			if t, _ := act["targetId"].(string); t == "watch-next-feed" {
				if items, ok := act["continuationItems"].([]any); ok && len(items) > 0 {
					act["continuationItems"] = []any{}
					changed = true
				}
			}
		}
	}
	return changed
}

// stripNextJSON applies stripWatchNext to a raw JSON body.
func stripNextJSON(body []byte, list listKind) []byte {
	var v map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return body
	}
	if !stripWatchNext(v, list) {
		return body
	}
	out, err := marshalNoEscape(v)
	if err != nil {
		return body
	}
	return out
}

var initialDataRe = regexp.MustCompile(`(?:var |window\["|window\.)ytInitialData"?\]? *= *`)

// stripInitialData applies stripWatchNext to the ytInitialData object
// embedded in a watch page.
func stripInitialData(body []byte, list listKind) []byte {
	loc := initialDataRe.FindIndex(body)
	if loc == nil {
		return body
	}
	start := loc[1]
	dec := json.NewDecoder(bytes.NewReader(body[start:]))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		return body
	}
	end := start + int(dec.InputOffset())
	if !stripWatchNext(v, list) {
		return body
	}
	enc, err := marshalNoEscape(v)
	if err != nil {
		return body
	}
	// Inside a <script>, "</" must not appear verbatim.
	enc = bytes.ReplaceAll(enc, []byte("</"), []byte(`<\/`))
	out := make([]byte, 0, len(body))
	out = append(out, body[:start]...)
	out = append(out, enc...)
	return append(out, body[end:]...)
}

func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func dig(m map[string]any, path ...string) map[string]any {
	for _, k := range path {
		if m == nil {
			return nil
		}
		m = asMap(m[k])
	}
	return m
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
