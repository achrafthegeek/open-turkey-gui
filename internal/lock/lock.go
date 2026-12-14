// Package lock implements Open Turkey's "typing challenge" mechanism.
//
// This package is the ONLY way to release a locked block. The idea is to add
// friction: when you are tempted to open something blocked (social media,
// games, etc.), you must type a long random string — character by character,
// without mistakes.
//
// It is not real security; anyone with access to the code could bypass it.
// The point is PSYCHOLOGICAL: the tedious task of typing hundreds of random
// characters gives you time to reconsider whether you really need to unlock.
// Most of the time you give up — which is exactly what you wanted.
//
// Why crypto/rand instead of math/rand? math/rand is pseudo-random and
// predictable if the seed is known, so someone clever could predict the
// string and paste it instead of typing. crypto/rand draws from the OS
// entropy source (/dev/urandom on Linux) and is unpredictable. Overkill for
// this use case, perhaps, but it is the right thing to do and costs nothing.
package lock

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"

	"github.com/achrafthegeek/open-turkey-gui/pkg/model"
)

// DefaultLockChars is the default challenge length.
// 300 characters is tedious enough to type without being impossible: it takes
// most people 3-5 minutes — long enough for the "I need to check Instagram
// RIGHT NOW" impulse to pass.
const DefaultLockChars = 300

// charset is the set of characters the challenge is drawn from: lowercase,
// uppercase, digits and symbols. Mixing character classes slows typing down
// because you keep switching between Shift, digits and letters. That is
// intentional — more difficulty, more friction.
const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!@#$%&*"

// GenerateChallenge returns a random string of the given length, with each
// character picked uniformly from charset using crypto/rand.
func GenerateChallenge(length int) (string, error) {
	// crypto/rand works with big.Int because it was built for cryptography,
	// where numbers can have hundreds of digits.
	charsetSize := big.NewInt(int64(len(charset)))

	result := make([]byte, length)
	for i := 0; i < length; i++ {
		// rand.Int returns a uniform random number in [0, charsetSize).
		// It only fails if the OS entropy source is unavailable.
		index, err := rand.Int(rand.Reader, charsetSize)
		if err != nil {
			return "", fmt.Errorf("failed to generate random character at position %d: %w", i, err)
		}
		result[i] = charset[index.Int64()]
	}
	return string(result), nil
}

// Verify compares the typed text against the challenge, character by
// character.
//
// It does no I/O: the caller (the CLI in a terminal, or the daemon serving the
// GUI) decides how to present the result. On a mismatch, Position gives the
// (1-based) index of the first wrong character, to help the user on the next
// attempt.
func Verify(challenge, input string) model.UnlockResult {
	res := model.UnlockResult{
		OK:          input == challenge,
		TypedLen:    len(input),
		RequiredLen: len(challenge),
	}
	if res.OK {
		return res
	}

	minLen := len(input)
	if len(challenge) < minLen {
		minLen = len(challenge)
	}
	for i := 0; i < minLen; i++ {
		if input[i] != challenge[i] {
			res.Position = i + 1
			res.Expected = string(challenge[i])
			res.Got = string(input[i])
			return res
		}
	}
	// One text is a prefix of the other: the difference is only in length
	// (TypedLen vs RequiredLen).
	return res
}

// FormatChallenge wraps the challenge into fixed-width lines for display.
func FormatChallenge(text string, lineWidth int) string {
	return formatChallenge(text, lineWidth)
}

// formatChallenge wraps the challenge text into fixed-width lines.
//
// Without it, a 300-character string would run off the terminal on a single
// line. With lineWidth=70 it becomes:
//
//	aB3!kZ$m9QxY7pL#nW2vR8dF0jH5... (70 characters)
//	tK4gM1sA6bC3eI9oU0wX7yZ2qJ5r... (70 characters)
//	fD8hN4lP0mV6kB1aS3cG9iO5uW7x... (70 characters)
//	eR2tY4jL6nH8pF0qZ (remainder)
//
// This makes it much easier to read and to keep track of your place while
// typing.
func formatChallenge(text string, lineWidth int) string {
	if len(text) <= lineWidth {
		return text
	}

	var builder strings.Builder
	for i := 0; i < len(text); i += lineWidth {
		end := i + lineWidth
		if end > len(text) {
			end = len(text)
		}
		builder.WriteString(text[i:end])
		// Newline after every chunk except the last.
		if end < len(text) {
			builder.WriteByte('\n')
		}
	}
	return builder.String()
}
