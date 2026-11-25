// Broadcast: the userbot posts adverts into chats ("advertising passes").

export type UserbotState = "disabled" | "connecting" | "need_login" | "code_sent" | "need_password" | "ready";

export interface UserbotStatus {
  state: UserbotState;
  phone?: string;
  username?: string;
  name?: string;
  user_id?: number;
  last_error?: string;
}

export interface BroadcastChat {
  id: number;
  ref: string;
  title: string;
  keywords: string[];
  note: string;
  enabled: boolean;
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
export type BroadcastSendStatus = "queued" | "sending" | "sent" | "failed" | "skipped";

export interface BroadcastRunAd {
  id: number;
  title: string;
  channel_title: string;
  sends: number;
  joins: number;
}

export interface BroadcastRun {
  id: number;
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
  sent: number;
  failed: number;
  skipped: number;
  survived: number;
  deleted: number;
  joins: number;
  active: number;
}

export interface BroadcastSend {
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
  survived: boolean | null;
  checks: number;
  checked_at: string | null;
  sent_at: string | null;
  joins: number;
  created_at: string;
}

export interface BroadcastRunDetail extends BroadcastRun {
  sends: BroadcastSend[];
}

export interface BroadcastRunInput {
  name: string;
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
