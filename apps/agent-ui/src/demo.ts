import type { SnipType } from "@snipwise/converters/types";
import demoMoodboard from "./assets/demo-moodboard.svg?url";

export interface DemoSnip {
  id: string;
  type: SnipType;
  title: string;
  content: string;
	imageUrl?: string;
  source: string;
  sourceKind: "browser" | "editor" | "design" | "notes" | "system";
  age: string;
  createdAtMs?: number;
  folder: string;
  labels?: string[];
  pinned?: boolean;
  favorite?: boolean;
  language?: string;
}

export const demoSnips: DemoSnip[] = [
  {
    id: "design-note",
    type: "text",
    title: "A thought worth keeping",
    content: "Good tools get out of the way. Great tools give your ideas somewhere to land.",
    source: "Google Keep",
    sourceKind: "notes",
    age: "Just now",
    folder: "Ideas",
    pinned: true,
    labels: ["inspiration", "writing"],
  },
  {
    id: "palette",
    type: "color",
    title: "Lavender dusk",
    content: "#B69CFF",
    source: "Figma",
    sourceKind: "design",
    age: "2 min ago",
    folder: "Brand assets",
    favorite: true,
    labels: ["palette", "brand"],
  },
  {
    id: "endpoint",
    type: "code",
    title: "API response",
    content: '{\n  "status": "ready",\n  "items": 24,\n  "synced": true\n}',
    source: "VS Code",
    sourceKind: "editor",
    age: "8 min ago",
    folder: "Work",
    language: "JSON",
    labels: ["api"],
  },
  {
    id: "article",
    type: "link",
    title: "Designing for the details",
    content: "https://www.awwwards.com/",
    source: "Chrome",
    sourceKind: "browser",
    age: "12 min ago",
    folder: "Reading list",
    labels: ["read later"],
  },
  {
    id: "image-board",
    type: "image",
    title: "Interface moodboard",
    content: "Image preview · 1440 × 960",
    imageUrl: demoMoodboard,
    source: "Google Photos",
    sourceKind: "system",
    age: "35 min ago",
    folder: "Brand assets",
    labels: ["moodboard"],
  },
  {
    id: "launch-copy",
    type: "text",
    title: "Launch intro",
    content: "Copy once. Find it instantly. Use it anywhere.",
    source: "Google Docs",
    sourceKind: "notes",
    age: "Yesterday",
    folder: "Ideas",
    favorite: true,
    labels: ["launch"],
  },
  {
    id: "green",
    type: "color",
    title: "Fresh mint",
    content: "#73D6AA",
    source: "Figma",
    sourceKind: "design",
    age: "Yesterday",
    folder: "Brand assets",
  },
  {
    id: "repo-link",
    type: "link",
    title: "Snipwise on GitHub",
    content: "https://github.com/AkshitBhandariCodes/SnipWise-Extension",
    source: "Chrome",
    sourceKind: "browser",
    age: "2 days ago",
    folder: "Work",
  },
  {
    id: "css-token",
    type: "code",
    title: "Surface token",
    content: ":root {\n  --surface-raised: #ffffff;\n  --radius-card: 18px;\n}",
    source: "VS Code",
    sourceKind: "editor",
    age: "2 days ago",
    folder: "Work",
    language: "CSS",
  },
];

export const typeLabels: Record<SnipType, string> = {
  text: "Text",
  code: "Code",
  link: "Link",
  color: "Color",
  image: "Image",
};

export const typeOrder: SnipType[] = ["text", "code", "link", "color", "image"];
