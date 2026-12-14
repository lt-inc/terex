// Broadcast: the userbot posts adverts into chats ("advertising passes").

export type UserbotState = "disabled" | "connecting" | "need_login" | "code_sent" | "need_password" | "ready";

export interface UserbotStatus {
  paused?: boolean;
  proxy_mode?: "direct" | "shared" | "personal";
  slots?: number;
  ready_count?: number;
  state: UserbotState;
  phone?: string;
  username?: string;
  name?: string;
  user_id?: number;
  last_error?: string;
  code_delivery?: string;
}

export interface UserbotOverview extends UserbotStatus {
  slot: number;
  pause_until?: string;
  pause_reason?: string;
  active_run_id?: number;
  stats: { sent: number; deleted: number; joins: number; failed: number; denied: number; uncertain: number; pending: number; last_sent?: string };
}

export interface BroadcastChat {
  restricted_accounts?: number;
  id: number;
  ref: string;
  title: string;
  keywords: string[];
  note: string;
  rules_url: string;
  enabled: boolean;
  all_channels: boolean;
  channel_ids: number[];
  subscription_moderator_id: number;
  blacklisted_at: string | null;
  blacklist_reason: string;
  cooldown_hours: number;
  joined_at: string | null;
  last_error: string;
  sent: number;
  survived: number;
  deleted: number;
  joins: number;
  last_sent_at: string | null;
  created_at: string;
}

export type BroadcastRunStatus = "running" | "paused" | "done" | "cancelled";
export type BroadcastSendStatus = "queued" | "sending" | "awaiting_join" | "sent" | "failed" | "skipped";

export interface BroadcastRunAd {
  id: number;
  channel_id: number;
  title: string;
  channel_title: string;
  sends: number;
  joins: number;
}

export interface BroadcastRun {
  campaign_channel_id?: number;
  repeat_hours?: number;
  include_new_chats?: boolean;
  repeat_at?: string | null;
  repeat_parent_id?: number | null;
  id: number;
  channel_id: number | null;
  name: string;
  status: BroadcastRunStatus;
  delay_min: number;
  delay_max: number;
  next_at: string | null;
  started_at: string | null;
  finished_at: string | null;
  created_at: string;
  ads: BroadcastRunAd[];
  total: number;
  queued: number;
  awaiting_join: number;
  sent: number;
  failed: number;
  skipped: number;
  survived: number;
  deleted: number;
  joins: number;
  active: number;
}

export interface BroadcastSend {
  userbot_id?: number | null;
  id: number;
  run_id: number;
  chat_id: number;
  chat_ref: string;
  chat_title: string;
  ad_post_id: number;
  ad_title: string;
  status: BroadcastSendStatus;
  error: string;
  invite_link: string;
  message_id: number | null;
  first_message_id: number | null;
  subscription_channel_id: number | null;
  subscription_state: string;
  subscription_note: string;
  subscription_retried: boolean;
  moderator_checked?: boolean;
  uncertain: boolean;
  processed_at?: string;
  membership_denied?: boolean;
  retryable?: boolean;
  survived: boolean | null;
  checks: number;
  checked_at: string | null;
  sent_at: string | null;
  joins: number;
  created_at: string;
}

export interface BroadcastAccountLoad {
  paused?: boolean;
  slot?: number;
  user_id?: number;
  name?: string;
  state: string;
  processed: number;
  sent: number;
  pause_until?: string;
  pause_reason?: string;
  active_run_id?: number;
  active_chat?: string;
}

export interface BroadcastRunDetail extends BroadcastRun {
  sends: BroadcastSend[];
  accounts?: BroadcastAccountLoad[];
  eta_seconds?: number;
}

export interface BroadcastRunInput {
  repeat_hours?: number;
  include_new_chats?: boolean;
  name: string;
  channel_id: number;
  ad_ids: number[];
  chat_ids: number[];
  delay_min: number;
  delay_max: number;
  paused: boolean;
}

export interface BroadcastImportResult {
  created: number;
  skipped: number;
  errors: string[];
}

export interface ChatSearchProfile {
  channel_id: number;
  provider: string;
  phrases: string[];
  language: string;
  enabled: boolean;
  interval_days: number;
  next_at: string | null;
  latest: {
    id: number;
    status: "queued" | "running" | "done" | "failed";
    requested_at: string;
    finished_at: string | null;
    requests: number;
    added: number;
    error: string;
  } | null;
}

export type CampaignMode = "preview" | "active" | "paused";

export interface BroadcastCampaign {
  channel_id: number;
  ad_post_id: number;
  mode: CampaignMode;
  interval_hours: number;
}

export interface CampaignOverview extends BroadcastCampaign {
  delivery_enabled: boolean;
  sources: {
    url: string;
    updated_at: string | null;
    entries: number;
    approved: number;
    last_error: string;
    github_license?: string;
  }[];
  placements: {
    ref: string;
    title: string;
    rules_url: string;
    topic_id: number;
    status: string;
    next_at: string | null;
    last_run_id: number | null;
    source_url: string;
  }[];
}

export interface ChatFinding {
  id: number;
  ref: string;
  title: string;
  member_count: number | null;
  source: string;
  source_url: string;
  phrases: string[];
  found_at: string;
  chat_id: number | null;
  chat_channel_ids: number[];
  chat_is_common: boolean;
}
