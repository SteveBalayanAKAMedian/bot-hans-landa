package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/config"
	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/storage"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Admin struct {
	Store  *storage.Store
	Cfg    *config.Config
	Logger *slog.Logger
}

func (a *Admin) HandleStart(ctx context.Context, b *bot.Bot, update *models.Update) {
	if !a.authorisedDM(update) {
		return
	}
	if err := a.Store.SetMeta(ctx, "admin_dm_bootstrapped_at", fmt.Sprintf("%d", time.Now().Unix())); err != nil {
		a.Logger.Warn("set meta failed", "err", err)
	}
	a.reply(ctx, b, update, ""+
		"Bot-hans-landa reporting for duty.\n\n"+
		"I will now track member activity in the configured chat and DM you weekly with kick candidates.\n\n"+
		"Commands:\n"+
		"  /status — current counts\n"+
		"  /spare @user — add @user to the no-kick list\n"+
		"  /unspare @user — remove @user from the no-kick list\n"+
		"  /sparelist — list spared members\n",
	)
}

func (a *Admin) HandleStatus(ctx context.Context, b *bot.Bot, update *models.Update) {
	if !a.authorisedDM(update) {
		return
	}
	before := time.Now().Add(-a.Cfg.ActivityWindow)
	stats, err := a.Store.Stats(ctx, before, []int64{a.Cfg.AdminUserID})
	if err != nil {
		a.reply(ctx, b, update, "Status query failed: "+err.Error())
		return
	}
	lastSweep, _ := a.Store.GetMeta(ctx, "last_sweep_at")
	a.reply(ctx, b, update, fmt.Sprintf(
		"Status\n"+
			"  Tracked members:  %d\n"+
			"  Currently in chat: %d\n"+
			"  Spared:           %d\n"+
			"  Current candidates: %d (last_seen < %s)\n"+
			"  Last sweep:       %s\n",
		stats.Tracked, stats.InChat, stats.Spared, stats.Candidates,
		before.Format(time.RFC3339), formatMaybeUnix(lastSweep),
	))
}

func (a *Admin) HandleSpare(ctx context.Context, b *bot.Bot, update *models.Update) {
	if !a.authorisedDM(update) {
		return
	}
	arg := commandArg(update.Message.Text)
	if arg == "" {
		a.reply(ctx, b, update, "Usage: /spare @username")
		return
	}
	id, err := a.resolveUser(ctx, arg)
	if err != nil {
		a.reply(ctx, b, update, fmt.Sprintf("Cannot resolve %q: %s. The user must have been observed by the bot at least once (sent a message, reacted, voted, or pressed a button).", arg, err.Error()))
		return
	}
	if err := a.Store.Spare(ctx, id, a.Cfg.AdminUserID, time.Now()); err != nil {
		a.reply(ctx, b, update, "Spare failed: "+err.Error())
		return
	}
	a.reply(ctx, b, update, fmt.Sprintf("Spared %s. They will not appear as a kick candidate.", arg))
}

func (a *Admin) HandleUnspare(ctx context.Context, b *bot.Bot, update *models.Update) {
	if !a.authorisedDM(update) {
		return
	}
	arg := commandArg(update.Message.Text)
	if arg == "" {
		a.reply(ctx, b, update, "Usage: /unspare @username")
		return
	}
	id, err := a.resolveUser(ctx, arg)
	if err != nil {
		a.reply(ctx, b, update, fmt.Sprintf("Cannot resolve %q: %s.", arg, err.Error()))
		return
	}
	removed, err := a.Store.Unspare(ctx, id)
	if err != nil {
		a.reply(ctx, b, update, "Unspare failed: "+err.Error())
		return
	}
	if !removed {
		a.reply(ctx, b, update, fmt.Sprintf("%s was not on the spare list.", arg))
		return
	}
	a.reply(ctx, b, update, fmt.Sprintf("Removed %s from spare list.", arg))
}

func (a *Admin) HandleSpareList(ctx context.Context, b *bot.Bot, update *models.Update) {
	if !a.authorisedDM(update) {
		return
	}
	list, err := a.Store.Spared(ctx)
	if err != nil {
		a.reply(ctx, b, update, "Spare list query failed: "+err.Error())
		return
	}
	if len(list) == 0 {
		a.reply(ctx, b, update, "No spared members.")
		return
	}
	var sb strings.Builder
	sb.WriteString("Spared members:\n")
	for _, m := range list {
		sb.WriteString("  ")
		sb.WriteString(displayName(m))
		sb.WriteString("\n")
	}
	a.reply(ctx, b, update, sb.String())
}

func (a *Admin) authorisedDM(update *models.Update) bool {
	msg := update.Message
	if msg == nil || msg.From == nil {
		return false
	}
	if msg.Chat.Type != models.ChatTypePrivate {
		return false
	}
	return msg.From.ID == a.Cfg.AdminUserID
}

func (a *Admin) reply(ctx context.Context, b *bot.Bot, update *models.Update, text string) {
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: update.Message.Chat.ID,
		Text:   text,
	})
	if err != nil {
		a.Logger.Warn("admin reply failed", "err", err)
	}
}

func (a *Admin) resolveUser(ctx context.Context, arg string) (int64, error) {
	handle := strings.TrimPrefix(arg, "@")
	if handle == "" {
		return 0, errors.New("empty username")
	}
	return a.Store.FindByUsername(ctx, handle)
}

func commandArg(text string) string {
	parts := strings.Fields(text)
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

func displayName(m storage.Member) string {
	if m.Username != "" {
		return "@" + m.Username
	}
	if m.FirstName != "" {
		return fmt.Sprintf("%s (id %d)", m.FirstName, m.UserID)
	}
	return fmt.Sprintf("id %d", m.UserID)
}

func formatMaybeUnix(s string) string {
	if s == "" {
		return "never"
	}
	var t int64
	if _, err := fmt.Sscanf(s, "%d", &t); err != nil {
		return s
	}
	return time.Unix(t, 0).Format(time.RFC3339)
}
