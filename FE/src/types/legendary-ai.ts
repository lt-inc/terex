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



export type LAIPresetKind = "role" | "style";

export interface LAIPreset {
  kind: LAIPresetKind;
  slug: string;
  emoji: string;
  title: string;
  prompt: string;
  enabled: boolean;
}
