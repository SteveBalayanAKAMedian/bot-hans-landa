package sweep

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/config"
	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/storage"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Sweeper struct {
	Store  *storage.Store
	Cfg    *config.Config
	Logger *slog.Logger
}

func New(store *storage.Store, cfg *config.Config, logger *slog.Logger) *Sweeper {
	return &Sweeper{Store: store, Cfg: cfg, Logger: logger}
}

// Run blocks until ctx is cancelled, firing one sweep per SweepInterval and once at startup after a short delay.
func (s *Sweeper) Run(ctx context.Context, b *bot.Bot) {
	// Small initial delay so we don't sweep before the admin has had a chance to /start.
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.runOnce(ctx, b)
			timer.Reset(s.Cfg.SweepInterval)
		}
	}
}

func (s *Sweeper) runOnce(ctx context.Context, b *bot.Bot) {
	now := time.Now()
	exclude, err := s.adminExcludeList(ctx, b)
	if err != nil {
		s.Logger.Warn("could not fetch chat admins, proceeding with admin-only exclude", "err", err)
		exclude = []int64{s.Cfg.AdminUserID}
	}
	before := now.Add(-s.Cfg.ActivityWindow)
	candidates, err := s.Store.Candidates(ctx, before, exclude)
	if err != nil {
		s.Logger.Error("candidates query failed", "err", err)
		return
	}
	if err := s.Store.SetMeta(ctx, "last_sweep_at", fmt.Sprintf("%d", now.Unix())); err != nil {
		s.Logger.Warn("set meta last_sweep_at failed", "err", err)
	}
	if len(candidates) == 0 {
		s.Logger.Info("sweep: no candidates")
		return
	}
	s.Logger.Info("sweep: candidates found", "count", len(candidates))
	for _, c := range candidates {
		s.sendCandidateDM(ctx, b, c)
	}
}

func (s *Sweeper) adminExcludeList(ctx context.Context, b *bot.Bot) ([]int64, error) {
	admins, err := b.GetChatAdministrators(ctx, &bot.GetChatAdministratorsParams{ChatID: s.Cfg.ChatID})
	if err != nil {
		return nil, err
	}
	out := []int64{s.Cfg.AdminUserID}
	for _, cm := range admins {
		switch cm.Type {
		case models.ChatMemberTypeOwner:
			if cm.Owner != nil && cm.Owner.User != nil {
				out = append(out, cm.Owner.User.ID)
			}
		case models.ChatMemberTypeAdministrator:
			if cm.Administrator != nil {
				out = append(out, cm.Administrator.User.ID)
			}
		}
	}
	return out, nil
}

func (s *Sweeper) sendCandidateDM(ctx context.Context, b *bot.Bot, c storage.Member) {
	lastSeen := time.Unix(c.LastSeenUnix, 0).UTC().Format(time.RFC3339)
	text := fmt.Sprintf(
		"Inactive candidate\n"+
			"  Name: %s\n"+
			"  Last seen: %s (%s)\n",
		candidateName(c), lastSeen, c.LastSeenKind,
	)
	kb := &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: "Kick", CallbackData: "kick:" + strconv.FormatInt(c.UserID, 10)},
			{Text: "Skip", CallbackData: "skip:" + strconv.FormatInt(c.UserID, 10)},
		}},
	}
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      s.Cfg.AdminUserID,
		Text:        text,
		ReplyMarkup: kb,
	})
	if err != nil {
		// Most common cause: admin has not /start-ed the bot yet.
		s.Logger.Warn("DM to admin failed", "user_id", c.UserID, "err", err)
	}
}

func (s *Sweeper) HandleKick(ctx context.Context, b *bot.Bot, update *models.Update) {
	cq := update.CallbackQuery
	if cq == nil {
		return
	}
	if cq.From.ID != s.Cfg.AdminUserID {
		_, _ = b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID, Text: "Admin only.", ShowAlert: true,
		})
		return
	}
	target, ok := parseCallbackUserID(cq.Data, "kick:")
	if !ok {
		s.Logger.Warn("bad kick callback data", "data", cq.Data)
		return
	}
	if _, err := b.BanChatMember(ctx, &bot.BanChatMemberParams{
		ChatID: s.Cfg.ChatID, UserID: target,
	}); err != nil {
		_, _ = b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID, Text: "Kick failed: " + err.Error(), ShowAlert: true,
		})
		return
	}
	if err := s.Store.MarkLeft(ctx, target); err != nil {
		s.Logger.Warn("MarkLeft after kick failed", "err", err)
	}
	s.editDecisionMessage(ctx, b, cq, "[KICKED]")
	_, _ = b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: cq.ID, Text: "Kicked."})
}

func (s *Sweeper) HandleSkip(ctx context.Context, b *bot.Bot, update *models.Update) {
	cq := update.CallbackQuery
	if cq == nil {
		return
	}
	if cq.From.ID != s.Cfg.AdminUserID {
		_, _ = b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{
			CallbackQueryID: cq.ID, Text: "Admin only.", ShowAlert: true,
		})
		return
	}
	s.editDecisionMessage(ctx, b, cq, "[SKIPPED — will re-check next sweep]")
	_, _ = b.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: cq.ID, Text: "Skipped."})
}

// editDecisionMessage rewrites the candidate DM to show the outcome and removes the buttons.
func (s *Sweeper) editDecisionMessage(ctx context.Context, b *bot.Bot, cq *models.CallbackQuery, suffix string) {
	if cq.Message.Message == nil {
		return
	}
	orig := cq.Message.Message
	newText := orig.Text + "\n" + suffix
	_, err := b.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:    orig.Chat.ID,
		MessageID: orig.ID,
		Text:      newText,
	})
	if err != nil {
		s.Logger.Warn("edit candidate DM failed", "err", err)
	}
}

func parseCallbackUserID(data, prefix string) (int64, bool) {
	rest := strings.TrimPrefix(data, prefix)
	if rest == data {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

func candidateName(m storage.Member) string {
	if m.Username != "" {
		return "@" + m.Username
	}
	if m.FirstName != "" {
		return fmt.Sprintf("%s (id %d)", m.FirstName, m.UserID)
	}
	return fmt.Sprintf("id %d", m.UserID)
}
