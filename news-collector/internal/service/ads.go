package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/llm"
	"terex/news-collector/internal/repository/telegram"
)

const (
	maxAdItems     = 10
	maxAdImage     = 5 << 20
	maxAdTitle     = 120
	maxAdTemplate  = 8000
	maxAdPrompt    = 2000
	adNewsChoices  = 20
	maxTeaserInput = 400
)

// ---- templates ----

func (s *Service) ListAdTemplates(ctx context.Context) ([]domain.AdTemplate, error) {
	return s.store.AdTemplates(ctx)
}

func (s *Service) GetAdTemplate(ctx context.Context, id int64) (domain.AdTemplate, error) {
	return s.store.AdTemplate(ctx, id)
}

func (s *Service) SaveAdTemplate(ctx context.Context, t domain.AdTemplate) (domain.AdTemplate, error) {
	t.Name = strings.TrimSpace(t.Name)
	t.TeaserPrompt = strings.TrimSpace(t.TeaserPrompt)
	switch {
	case t.Name == "" || len([]rune(t.Name)) > maxAdTitle:
		return t, fmt.Errorf("%w: the name must be 1-%d characters", domain.ErrInvalid, maxAdTitle)
	case len([]rune(t.Body)) > maxAdTemplate:
		return t, fmt.Errorf("%w: the template is longer than %d characters", domain.ErrInvalid, maxAdTemplate)
	case t.NewsCount < 0 || t.NewsCount > 5:
		return t, fmt.Errorf("%w: the number of news must be 0-5", domain.ErrInvalid)
	case len([]rune(t.TeaserPrompt)) > maxAdPrompt:
		return t, fmt.Errorf("%w: the teaser instructions are longer than %d characters", domain.ErrInvalid, maxAdPrompt)
	}
	if err := ValidateAdTemplate(t.Body); err != nil {
		return t, err
	}
	if _, err := s.store.Channel(ctx, t.ChannelID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return t, fmt.Errorf("%w: choose a channel", domain.ErrInvalid)
		}
		return t, err
	}
	if t.ImageID != nil {
		if _, err := s.store.AdImage(ctx, *t.ImageID); err != nil {
			return t, fmt.Errorf("%w: the picture was not found, upload it again", domain.ErrInvalid)
		}
	}
	return s.store.SaveAdTemplate(ctx, t)
}

func (s *Service) DeleteAdTemplate(ctx context.Context, id int64) error {
	return s.store.DeleteAdTemplate(ctx, id)
}

// ---- pictures ----

var adImageTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

// SaveAdImage stores an uploaded picture; the type is taken from the bytes, not from the client.
func (s *Service) SaveAdImage(ctx context.Context, data []byte) (int64, error) {
	if len(data) == 0 || len(data) > maxAdImage {
		return 0, fmt.Errorf("%w: the picture must be up to %d MB", domain.ErrInvalid, maxAdImage>>20)
	}
	ct := http.DetectContentType(data)
	if !adImageTypes[ct] {
		return 0, fmt.Errorf("%w: only JPEG, PNG and WebP pictures are supported", domain.ErrInvalid)
	}
	return s.store.SaveAdImage(ctx, ct, data)
}

func (s *Service) AdImage(ctx context.Context, id int64) (domain.AdImage, error) {
	return s.store.AdImage(ctx, id)
}

// ---- news to link ----

// AdChannelNews lists the channel's recent published posts that an advert can link to.
func (s *Service) AdChannelNews(ctx context.Context, channelID int64, limit int) ([]domain.AdNews, error) {
	ch, err := s.store.Channel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	news, err := s.store.ChannelNews(ctx, channelID, limit)
	if err != nil {
		return nil, err
	}
	for i := range news {
		news[i].URL = TelegramPostURL(ch.ChatID, news[i].MessageID)
	}
	return news, nil
}

// ---- adverts ----

// AdInput describes an advert to preview or create. Items carry post ids and teasers; links are
// always built from the posts themselves. Nil items mean "the template's number of latest news".
type AdInput struct {
	TemplateID int64           `json:"template_id"`
	Title      string          `json:"title"`
	Items      []domain.AdItem `json:"items"`
	ImageID    *int64          `json:"image_id"`
}

// AdPreview is the rendered text with its length, before or after the invite link exists.
type AdPreview struct {
	HTML    string          `json:"html"`
	Items   []domain.AdItem `json:"items"`
	ImageID *int64          `json:"image_id"`
	Length  int             `json:"length"`
	Limit   int             `json:"limit"`
}

type adContext struct {
	tpl domain.AdTemplate
	ch  domain.Channel
}

func (s *Service) adContext(ctx context.Context, templateID int64) (adContext, error) {
	tpl, err := s.store.AdTemplate(ctx, templateID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return adContext{}, fmt.Errorf("%w: choose a template", domain.ErrInvalid)
		}
		return adContext{}, err
	}
	ch, err := s.store.Channel(ctx, tpl.ChannelID)
	return adContext{tpl: tpl, ch: ch}, err
}

// resolveItems checks that every item is a published post of the channel and fills its link; an empty
// teaser becomes the post title.
func (s *Service) resolveItems(ctx context.Context, ac adContext, items []domain.AdItem) ([]domain.AdItem, error) {
	if items == nil {
		news, err := s.store.ChannelNews(ctx, ac.ch.ID, ac.tpl.NewsCount)
		if err != nil {
			return nil, err
		}
		items = make([]domain.AdItem, 0, len(news))
		for _, n := range news {
			items = append(items, domain.AdItem{PostID: n.PostID})
		}
	}
	if len(items) > maxAdItems {
		return nil, fmt.Errorf("%w: at most %d news", domain.ErrInvalid, maxAdItems)
	}
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.PostID)
	}
	news, err := s.store.ChannelNewsByIDs(ctx, ac.ch.ID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]domain.AdNews, len(news))
	for _, n := range news {
		byID[n.PostID] = n
	}
	out := make([]domain.AdItem, 0, len(items))
	seen := map[int64]bool{}
	for _, it := range items {
		n, ok := byID[it.PostID]
		if !ok {
			return nil, fmt.Errorf("%w: post %d is not a published post of «%s»", domain.ErrInvalid, it.PostID, ac.ch.Title)
		}
		if seen[it.PostID] {
			return nil, fmt.Errorf("%w: post %d is chosen twice", domain.ErrInvalid, it.PostID)
		}
		seen[it.PostID] = true
		text := strings.TrimSpace(it.Text)
		if text == "" {
			text = html.EscapeString(n.Title)
		}
		out = append(out, domain.AdItem{PostID: n.PostID, URL: TelegramPostURL(ac.ch.ChatID, n.MessageID), Text: text})
	}
	return out, nil
}

func (s *Service) renderAd(ac adContext, invite string, items []domain.AdItem, imageID *int64) (AdPreview, error) {
	text, err := RenderAd(ac.tpl.Body, AdRender{Invite: invite, Channel: ac.ch.Title, Items: items})
	if err != nil {
		return AdPreview{}, err
	}
	p := AdPreview{HTML: text, Items: items, ImageID: imageID, Length: plainLength(text), Limit: telegramLimit}
	if imageID != nil {
		p.Limit = captionLimit
	}
	return p, nil
}

func pickImage(in *int64, tpl domain.AdTemplate) *int64 {
	if in != nil {
		if *in == 0 { // explicit "no picture"
			return nil
		}
		return in
	}
	return tpl.ImageID
}

// PreviewAd renders an advert without creating its invite link. Errors in the teasers or the length
// are part of the answer's validation, so the panel can show them while editing.
func (s *Service) PreviewAd(ctx context.Context, in AdInput) (AdPreview, error) {
	ac, err := s.adContext(ctx, in.TemplateID)
	if err != nil {
		return AdPreview{}, err
	}
	items, err := s.resolveItems(ctx, ac, in.Items)
	if err != nil {
		return AdPreview{}, err
	}
	return s.renderAd(ac, previewInvite, items, pickImage(in.ImageID, ac.tpl))
}

// CreateAd makes the invite link and stores the advert. The text is checked before the link is
// created, so a rejected advert leaves no unused link behind.
func (s *Service) CreateAd(ctx context.Context, in AdInput) (domain.AdPost, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" || len([]rune(title)) > maxAdTitle {
		return domain.AdPost{}, fmt.Errorf("%w: the name must be 1-%d characters", domain.ErrInvalid, maxAdTitle)
	}
	ac, err := s.adContext(ctx, in.TemplateID)
	if err != nil {
		return domain.AdPost{}, err
	}
	items, err := s.resolveItems(ctx, ac, in.Items)
	if err != nil {
		return domain.AdPost{}, err
	}
	image := pickImage(in.ImageID, ac.tpl)
	if image != nil {
		if _, err := s.store.AdImage(ctx, *image); err != nil {
			return domain.AdPost{}, fmt.Errorf("%w: the picture was not found, upload it again", domain.ErrInvalid)
		}
	}
	draft, err := s.renderAd(ac, previewInvite, items, image)
	if err != nil {
		return domain.AdPost{}, err
	}
	if err = CheckAdLength(draft.HTML, image != nil); err != nil {
		return domain.AdPost{}, err
	}
	token, err := s.channelToken(ac.ch)
	if err != nil {
		return domain.AdPost{}, err
	}
	link, err := s.tg.CreateInviteLink(ctx, token, ac.ch.ChatID, title)
	if err != nil {
		return domain.AdPost{}, inviteError(err)
	}
	final, err := s.renderAd(ac, link.InviteLink, items, image)
	if err == nil {
		tplID := ac.tpl.ID
		var p domain.AdPost
		p, err = s.store.CreateAdPost(ctx, domain.AdPost{TemplateID: &tplID, ChannelID: ac.ch.ID, Title: title, Items: items, HTML: final.HTML, ImageID: image, InviteLink: link.InviteLink})
		if err == nil {
			s.log.Info("ad post created", "ad", p.ID, "channel", ac.ch.ID, "template", tplID)
			return p, nil
		}
	}
	if rerr := s.tg.RevokeInviteLink(context.WithoutCancel(ctx), token, ac.ch.ChatID, link.InviteLink); rerr != nil {
		s.log.Warn("unused invite link could not be revoked", "channel", ac.ch.ID, "err", rerr)
	}
	return domain.AdPost{}, err
}

func inviteError(err error) error {
	var tg *telegram.Error
	if errors.As(err, &tg) && tg.Permanent() {
		return fmt.Errorf("%w: Telegram refused to create the invite link (%s). The bot must be a channel admin with the right to invite users", domain.ErrInvalid, tg.Message)
	}
	return err
}

func (s *Service) ListAds(ctx context.Context, status string, limit int) ([]domain.AdPost, error) {
	return s.store.AdPosts(ctx, status, limit)
}

func (s *Service) GetAd(ctx context.Context, id int64) (domain.AdPost, error) {
	return s.store.AdPost(ctx, id)
}

// AdPatch changes an advert. New items re-render the text from the template; a new text is stored as
// written (it overrides the template). The invite link never changes. ImageID 0 removes the picture.
type AdPatch struct {
	Title   *string          `json:"title"`
	Items   *[]domain.AdItem `json:"items"`
	HTML    *string          `json:"html"`
	ImageID *int64           `json:"image_id"`
}

func (s *Service) EditAd(ctx context.Context, id int64, patch AdPatch) (domain.AdPost, error) {
	p, err := s.store.AdPost(ctx, id)
	if err != nil {
		return p, err
	}
	if patch.Title != nil {
		t := strings.TrimSpace(*patch.Title)
		if t == "" || len([]rune(t)) > maxAdTitle {
			return p, fmt.Errorf("%w: the name must be 1-%d characters", domain.ErrInvalid, maxAdTitle)
		}
		p.Title = t
	}
	if patch.ImageID != nil {
		if *patch.ImageID == 0 {
			p.ImageID = nil
		} else {
			if _, err := s.store.AdImage(ctx, *patch.ImageID); err != nil {
				return p, fmt.Errorf("%w: the picture was not found, upload it again", domain.ErrInvalid)
			}
			p.ImageID = patch.ImageID
		}
	}
	switch {
	case patch.HTML != nil:
		text := strings.TrimSpace(*patch.HTML)
		if text == "" {
			return p, fmt.Errorf("%w: the text is empty", domain.ErrInvalid)
		}
		if err := ValidateTelegramHTML(text); err != nil {
			return p, fmt.Errorf("%w: %v", domain.ErrInvalid, err)
		}
		p.HTML = text
	case patch.Items != nil:
		if p.TemplateID == nil {
			return p, fmt.Errorf("%w: the template was deleted; edit the text instead", domain.ErrInvalid)
		}
		ac, err := s.adContext(ctx, *p.TemplateID)
		if err != nil {
			return p, err
		}
		items, err := s.resolveItems(ctx, ac, *patch.Items)
		if err != nil {
			return p, err
		}
		r, err := s.renderAd(ac, p.InviteLink, items, p.ImageID)
		if err != nil {
			return p, err
		}
		p.Items, p.HTML = items, r.HTML
	}
	if err := CheckAdLength(p.HTML, p.ImageID != nil); err != nil {
		return p, err
	}
	return s.store.EditAdPost(ctx, p)
}

func (s *Service) ArchiveAd(ctx context.Context, id int64, archived bool) (domain.AdPost, error) {
	p, err := s.store.AdPost(ctx, id)
	if err != nil {
		return p, err
	}
	if p.Status == domain.AdRevoked {
		return p, fmt.Errorf("%w: the link is revoked", domain.ErrConflict)
	}
	status := domain.AdActive
	if archived {
		status = domain.AdArchived
	}
	return s.store.SetAdPostStatus(ctx, id, status)
}

// RevokeAd stops the invite link from admitting anyone. People who already joined are still counted.
func (s *Service) RevokeAd(ctx context.Context, id int64) (domain.AdPost, error) {
	p, err := s.store.AdPost(ctx, id)
	if err != nil {
		return p, err
	}
	if p.Status == domain.AdRevoked {
		return p, nil
	}
	ch, err := s.store.Channel(ctx, p.ChannelID)
	if err != nil {
		return p, err
	}
	token, err := s.channelToken(ch)
	if err != nil {
		return p, err
	}
	if err = s.tg.RevokeInviteLink(ctx, token, ch.ChatID, p.InviteLink); err != nil {
		return p, inviteError(err)
	}
	s.log.Info("ad invite link revoked", "ad", id)
	return s.store.SetAdPostStatus(ctx, id, domain.AdRevoked)
}

// SendAd delivers the finished advert to a person who started the channel's bot, so it can be forwarded
// with its formatting intact.
func (s *Service) SendAd(ctx context.Context, id, userID int64) error {
	p, err := s.store.AdPost(ctx, id)
	if err != nil {
		return err
	}
	ch, err := s.store.Channel(ctx, p.ChannelID)
	if err != nil {
		return err
	}
	token, err := s.channelToken(ch)
	if err != nil {
		return err
	}
	botID, _ := strconv.ParseInt(telegram.BotID(token), 10, 64)
	if _, err := s.store.AdRecipient(ctx, botID, userID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("%w: this person has not started @%s; send /start to the bot first", domain.ErrInvalid, ch.BotUsername)
		}
		return err
	}
	chat := strconv.FormatInt(userID, 10)
	if p.ImageID != nil && plainLength(p.HTML) <= captionLimit {
		img, err := s.store.AdImage(ctx, *p.ImageID)
		if err != nil {
			return err
		}
		_, err = s.tg.SendPhotoUpload(ctx, token, chat, "ad"+imageExt(img.ContentType), img.Data, p.HTML)
		return sendError(err)
	}
	_, err = s.tg.SendMessage(ctx, token, chat, p.HTML, false)
	return sendError(err)
}

func sendError(err error) error {
	var tg *telegram.Error
	if errors.As(err, &tg) && tg.Permanent() {
		return fmt.Errorf("%w: Telegram refused the message: %s", domain.ErrInvalid, tg.Message)
	}
	return err
}

func (s *Service) AdRecipients(ctx context.Context) ([]domain.AdRecipient, error) {
	return s.store.AdRecipients(ctx)
}

// ---- teasers ----

type teaserAnswer struct {
	Items []struct {
		PostID int64  `json:"post_id"`
		Text   string `json:"text"`
	} `json:"items"`
}

// GenerateTeasers asks the model for one hook line per post, in the tone of the template. A line the
// model breaks (bad markup) falls back to its plain text; a post the model skipped keeps its title.
func (s *Service) GenerateTeasers(ctx context.Context, templateID int64, postIDs []int64) ([]domain.AdItem, error) {
	ac, err := s.adContext(ctx, templateID)
	if err != nil {
		return nil, err
	}
	if len(postIDs) == 0 || len(postIDs) > maxAdItems {
		return nil, fmt.Errorf("%w: choose 1-%d news", domain.ErrInvalid, maxAdItems)
	}
	items := make([]domain.AdItem, 0, len(postIDs))
	for _, id := range postIDs {
		items = append(items, domain.AdItem{PostID: id})
	}
	if items, err = s.resolveItems(ctx, ac, items); err != nil {
		return nil, err
	}
	news, err := s.store.ChannelNewsByIDs(ctx, ac.ch.ID, postIDs)
	if err != nil {
		return nil, err
	}
	var ans teaserAnswer
	if err = s.llm.JSON(ctx, "", teaserPrompt(ac, news), &ans); err != nil {
		return nil, err
	}
	byID := map[int64]string{}
	for _, it := range ans.Items {
		byID[it.PostID] = cleanTeaser(it.Text)
	}
	for i := range items {
		if t := byID[items[i].PostID]; t != "" {
			items[i].Text = t
		}
	}
	return items, nil
}

func cleanTeaser(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if s == "" {
		return ""
	}
	if ValidateTelegramHTML(s) == nil {
		return s
	}
	return html.EscapeString(html.UnescapeString(tagRe.ReplaceAllString(s, "")))
}

func teaserPrompt(ac adContext, news []domain.AdNews) []llm.Message {
	var sys strings.Builder
	fmt.Fprintf(&sys, "You write teaser lines for an advertising post of the Telegram channel «%s».\n", ac.ch.Title)
	sys.WriteString("The advert lists a few recent news of the channel; each line links to one news post and must make the reader curious enough to open it and subscribe.\n\nRules:\n")
	sys.WriteString("- Write in the language of the news titles.\n")
	sys.WriteString("- Use only facts from the given post. Never invent numbers, names or events.\n")
	sys.WriteString("- One line per post, 40-110 characters, no line breaks.\n")
	sys.WriteString("- No links, no hashtags. No emoji at the start of the line (the template adds its own markers) unless the editor's instructions below ask for one.\n")
	sys.WriteString("- The only allowed markup is <b>…</b> and <tg-spoiler>…</tg-spoiler>; write &amp; &lt; &gt; for literal signs.\n")
	if strings.TrimSpace(ac.tpl.TeaserPrompt) != "" {
		sys.WriteString("\nInstructions from the channel editor (follow them):\n")
		sys.WriteString(ac.tpl.TeaserPrompt)
		sys.WriteString("\n")
	}
	example := html.UnescapeString(tagRe.ReplaceAllString(placeholder.ReplaceAllString(ac.tpl.Body, ""), ""))
	sys.WriteString("\nThe advert template, for tone only:\n")
	sys.WriteString(trimToLimit(example, 1500))
	sys.WriteString("\n\nAnswer with JSON only: {\"items\": [{\"post_id\": 123, \"text\": \"...\"}]}")
	var user strings.Builder
	user.WriteString("News posts:\n")
	for _, n := range news {
		fmt.Fprintf(&user, "\npost_id: %d\ntitle: %s\ntext: %s\n", n.PostID, n.Title, trimToLimit(n.Text, maxTeaserInput))
	}
	return []llm.Message{{Role: "system", Content: sys.String()}, {Role: "user", Content: user.String()}}
}
