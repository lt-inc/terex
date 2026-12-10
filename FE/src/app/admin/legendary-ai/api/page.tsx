"use client";
import ApiLimitsSettings from "@/components/legendary-ai/ApiLimitsSettings";
import { Page } from "@/components/legendary-ai/shared";

export default function LegendaryAIApiPage() {
  return (
    <Page title="Legendary AI: API" hint="Лимиты ключей lai-… на ai.legendary-trio.me. Наценка и курс кредитов настраиваются в ltID, ключ OpenRouter во вкладке AI.">
      <ApiLimitsSettings />
    </Page>
  );
}
