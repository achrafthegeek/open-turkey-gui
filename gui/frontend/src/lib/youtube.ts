// The standalone YouTube blocker is a built-in block (pkg/model.YouTubeBlock):
// it has everything a block has (start, timer, lock, schedules) but only
// YouTube rules, and it lives on the YouTube page, not in the Blocks list.
export const YOUTUBE_BLOCK = ":youtube";

export function isBuiltin(name: string): boolean {
  return name.startsWith(":");
}

export function displayName(name: string): string {
  return name === YOUTUBE_BLOCK ? "YouTube" : name;
}

// YouTube rules (pkg/model.YouTubeRules), in display order.

export interface YouTubeRule {
  key: string;
  label: string;
  help: string;
}

export const youtubeRules: YouTubeRule[] = [
  { key: "home", label: "Home feed", help: "The recommended videos on YouTube's front page." },
  { key: "shorts", label: "Shorts", help: "Shorts shelves, tabs and links. A Short you open plays as a normal video." },
  {
    key: "related",
    label: "Suggestions & autoplay",
    help: "Suggested videos next to and after a video, end screens, Mixes, and autoplay into a suggestion.",
  },
  { key: "subscriptions", label: "Subscriptions feed", help: "The feed of new videos from your subscriptions." },
  { key: "explore", label: "Explore & Trending", help: "Trending, Gaming, Music, News and the other algorithmic feeds." },
  { key: "search", label: "Search recommendations", help: "“For you”, “People also watched”, Mixes and Shorts mixed into search results." },
  { key: "comments", label: "Comments", help: "Comments under videos." },
];

export const allYouTubeRules = youtubeRules.map((r) => r.key);

export function youtubeLabel(key: string): string {
  return youtubeRules.find((r) => r.key === key)?.label ?? key;
}
