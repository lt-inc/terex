export interface LAISettings {
  markup: number; // multiplier over the OpenRouter cost
  credits_per_usd: number;
  min_balance_milli: number;
  rpm_per_key: number;
  maintenance: boolean;
}

export interface LAIKeyState {
  source: "none" | "env" | "terex";
  masked: string;
  configured: boolean;
}

export interface LAISettingsResponse {
  settings: LAISettings;
  defaults: LAISettings;
  openrouter: LAIKeyState;
}

export interface LAIKeyStatus {
  openrouter: LAIKeyState;
  key?: { label?: string; usage?: number; usage_daily?: number; usage_weekly?: number; usage_monthly?: number; limit?: number | null; limit_remaining?: number | null; is_free_tier?: boolean };
  credits?: { total_credits?: number; total_usage?: number };
  key_error?: string;
}

export interface LAISpendRow {
  day: string;
  model: string;
  requests: number;
  input_tokens: number;
  output_tokens: number;
  upstream_usd: number;
  charged_milli: number;
}

export interface LAISpend {
  since: string;
  days: number;
  totals: { requests: number; input_tokens: number; output_tokens: number; upstream_usd: number; charged_milli: number; active_users: number };
  rows: LAISpendRow[];
  top_users: { user_id: string; requests: number; upstream_usd: number; charged_milli: number }[];
  settings: LAISettings;
}

export interface LAISearch {
  daily_per_user: number; // searches per user per day; 0 turns the tool off
  results: number; // pages one search brings back
  model: string; // the cheap model that reads the pages
}

export interface LAIDocuments {
  max_mb: number;
  context_chars: number; // characters of documents sent with one question
  keep: number; // documents held by a dialogue at once
}

export type LAIPresetKind = "role" | "style";

export interface LAIPreset {
  kind: LAIPresetKind;
  slug: string;
  emoji: string;
  title: string;
  prompt: string;
  enabled: boolean;
}

export interface LAIApiLimits {
  free_daily_tokens: number; // tokens per user per Moscow day in the API's FREE mode (0 = the mode is closed)
}

export interface LAIMedia {
  video_models: string[]; // the first is the default
  music_models: string[];
  lyrics_model: string; // the chat model that writes the lyrics of a gift song
  markup_pct: number;
  default_duration: number;
  max_duration: number;
  default_aspect: string;
  audio: boolean;
  music_usd: number; // the price assumed for a track when credits are held
  max_active_per_user: number;
}

export interface LAIVideoModel {
  id: string; name: string; durations: number[]; aspect_ratios: string[]; first_frame: boolean; per_second_usd: number; audio: boolean;
}

export interface LAIAudioModel {
  id: string; name: string; description: string;
  kind: "music" | "audio"; // music = makes songs and tracks; audio = speech or sound
  prices: Record<string, number>; // USD by unit: prompt / completion per token, request per call, ...
}
