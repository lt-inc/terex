import { STAGE_LABEL, STATUS_LABEL, STATUS_TONE } from "@/lib/story";
import type { StoryStatus } from "@/types/story";

export default function StatusBadge({ status, stage }: { status: StoryStatus; stage?: string }) {
  const detail = status === "running" && stage ? ` · ${STAGE_LABEL[stage] ?? stage}` : "";
  return <span className={`inline-block whitespace-nowrap rounded-full px-2.5 py-0.5 text-xs font-medium ${STATUS_TONE[status]}`}>{STATUS_LABEL[status]}{detail}</span>;
}
