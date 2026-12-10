"use client";
import MediaSettings from "@/components/legendary-ai/MediaSettings";
import { Page } from "@/components/legendary-ai/shared";

export default function LegendaryAIMediaPage() {
  return (
    <Page title="Legendary AI: видео и музыка" hint="Команды бота /video, /animate (оживить фото), /music и /song (песня в подарок). Пока не выбрана ни одна модель, возможность выключена. Кредиты держатся при запуске, а списываются по факту.">
      <MediaSettings />
    </Page>
  );
}
