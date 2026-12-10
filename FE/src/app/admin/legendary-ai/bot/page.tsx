"use client";
import SearchDocsSettings from "@/components/legendary-ai/SearchDocsSettings";
import { Page } from "@/components/legendary-ai/shared";

export default function LegendaryAIBotPage() {
  return (
    <Page title="Legendary AI: бот, поиск и документы" hint="Что бот умеет в обычном чате кроме ответов: искать в интернете и читать PDF и DOCX. Изменения применяются в течение 30 секунд.">
      <SearchDocsSettings />
    </Page>
  );
}
