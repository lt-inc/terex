export type StoryStatus = "queued" | "running" | "rendered" | "submitted" | "skipped" | "failed";

export interface StoryFlow {
  id: string;
  name: string;
  language: string;
  category?: string;
  topics?: string[];
  voice?: string;
  accounts?: string[];
  daily_limit: number;
  approve_mode?: string;
  enabled: boolean;
  publish_delay_hours?: number;
}

export interface StoryPicture {
  title: string;
  url: string;
  page_url: string;
  width: number;
  height: number;
  license: string;
  author: string;
}

export interface StorySentence {
  text: string;
  tts_text?: string;
  visual?: { query?: string; file?: string };
}

export interface StoryScript {
  title: string;
  kicker?: string;
  description?: string;
  hashtags?: string[];
  sources?: string[];
  voice?: string;
  sentences: StorySentence[];
}

export interface Story {
  id: string;
  flow_id: string;
  topic: string;
  lang: string;
  status: StoryStatus;
  stage?: string;
  error?: string;
  cost_usd: number;
  script?: StoryScript;
  pictures?: StoryPicture[];
  dropped?: string[];
  wiki_url?: string;
  seconds?: number;
  terex_job_id?: string;
  attempts: number;
  publish_at?: string;
  created: string;
  updated: string;
}
