"use client";
import PresetsEditor from "@/components/legendary-ai/PresetsEditor";
import { Page } from "@/components/legendary-ai/shared";

export default function LegendaryAIPresetsPage() {
  return (
    <Page title="Legendary AI: роли и стили" hint="Кнопки, которые пользователи видят в боте и в мини-аппе: роли чата и стили картинок.">
      <PresetsEditor />
    </Page>
  );
}
