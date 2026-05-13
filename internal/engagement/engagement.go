package engagement

import (
	"context"
	"log/slog"
	"time"

	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/config"
	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/storage"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Poster struct {
	Store  *storage.Store
	Cfg    *config.Config
	Logger *slog.Logger
}

func New(store *storage.Store, cfg *config.Config, logger *slog.Logger) *Poster {
	return &Poster{Store: store, Cfg: cfg, Logger: logger}
}

func (p *Poster) Run(ctx context.Context, b *bot.Bot) {
	timer := time.NewTimer(1 * time.Minute)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			p.postOnce(ctx, b)
			timer.Reset(p.Cfg.EngagementInterval)
		}
	}
}

// postOnce is the placeholder content. We will replace the body and buttons with real prompts later.
func (p *Poster) postOnce(ctx context.Context, b *bot.Bot) {
	kb := &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: "A", CallbackData: "eng:a"},
			{Text: "B", CallbackData: "eng:b"},
		}},
	}
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      p.Cfg.ChatID,
		Text:        "[engagement placeholder — content TBD]",
		ReplyMarkup: kb,
	})
	if err != nil {
		p.Logger.Warn("engagement post failed", "err", err)
		return
	}
	if err := p.Store.SetMeta(ctx, "last_engagement_at", time.Now().Format(time.RFC3339)); err != nil {
		p.Logger.Warn("set meta last_engagement_at failed", "err", err)
	}
}

// HandleCallback records the presser as active. Any eng:* press counts.
func (p *Poster) HandleCallback(ctx context.Context, b *bot.Bot, update *models.Update) {
	cq := update.CallbackQuery
	if cq == nil {
		return
	}
	if cq.From.IsBot {
		_, _ = b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: cq.ID})
		return
	}
	m := storage.Member{
		UserID:    cq.From.ID,
		Username:  cq.From.Username,
		FirstName: cq.From.FirstName,
	}
	if err := p.Store.Touch(ctx, m, "button", time.Now()); err != nil {
		p.Logger.Warn("engagement touch failed", "user_id", cq.From.ID, "err", err)
	}
	_, _ = b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: cq.ID, Text: "Noted."})
}
