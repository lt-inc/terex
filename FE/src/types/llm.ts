export type LLMProvider = "openrouter" | "anthropic";
export type LLMScope = "clips" | "news" | "stories" | "quedula";

export interface LLMSettings {
  provider: LLMProvider;
  openrouter_model: string;
  anthropic_model: string;
  effort: string;
  updated_at?: string;
}

export interface LLMKeyInfo {
  label: string;
  usage: number;
  usage_daily: number;
  usage_weekly: number;
  usage_monthly: number;
  limit: number | null;
  limit_remaining: number | null;
  is_free_tier: boolean;
  total_credits?: number;
  total_usage?: number;
}

export interface LLMStatus {
  providers: Record<LLMProvider, boolean>;
  defaults: LLMSettings;
  openrouter_key?: LLMKeyInfo;
  key_error?: string;
}

export interface LLMOverview {
  scope: LLMScope;
  settings: LLMSettings | null;
  effective: LLMSettings;
  status: LLMStatus | null;
  error?: string;
}

export interface LLMUsageRow {
  day: string;
  service: string;
  operation: string;
  provider: string;
  model: string;
  requests: number;
  failed: number;
  input_tokens: number;
  output_tokens: number;
  cost_usd: number;
  priced_requests: number;
}

export interface LLMUsageReport {
  since: string;
  rows: LLMUsageRow[];
}

export interface LLMModel {
  id: string;
  name: string;
  context_length: number;
  prompt_per_m: number | null;
  completion_per_m: number | null;
}

export interface LLMModels {
  openrouter: LLMModel[];
  anthropic: string[];
  error?: string;
}
