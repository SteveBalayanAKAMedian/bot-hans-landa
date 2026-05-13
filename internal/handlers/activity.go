package handlers

import (
	"context"
	"log/slog"
	"time"

	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/storage"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Activity struct {
	Store  *storage.Store
	ChatID int64
	Logger *slog.Logger
}

func (a *Activity) OnMessage(ctx context.Context, _ *bot.Bot, update *models.Update) {
	msg := update.Message
	if msg == nil || msg.From == nil || msg.From.IsBot {
		return
	}
	if msg.Chat.ID != a.ChatID {
		return
	}
	a.touch(ctx, msg.From, "message", time.Unix(int64(msg.Date), 0))
}

func (a *Activity) OnReaction(ctx context.Context, _ *bot.Bot, update *models.Update) {
	r := update.MessageReaction
	if r == nil || r.User == nil || r.User.IsBot {
		return
	}
	if r.Chat.ID != a.ChatID {
		return
	}
	// An empty NewReaction means the user *removed* their reaction. Don't count that as activity.
	if len(r.NewReaction) == 0 {
		return
	}
	a.touch(ctx, r.User, "reaction", time.Unix(int64(r.Date), 0))
}

func (a *Activity) OnPollAnswer(ctx context.Context, _ *bot.Bot, update *models.Update) {
	pa := update.PollAnswer
	if pa == nil || pa.User == nil || pa.User.IsBot {
		return
	}
	// An empty OptionIDs means the user retracted their vote.
	if len(pa.OptionIDs) == 0 {
		return
	}
	a.touch(ctx, pa.User, "poll", time.Now())
}

func (a *Activity) touch(ctx context.Context, u *models.User, kind string, at time.Time) {
	m := storage.Member{
		UserID:    u.ID,
		Username:  u.Username,
		FirstName: u.FirstName,
	}
	if err := a.Store.Touch(ctx, m, kind, at); err != nil {
		a.Logger.Warn("touch failed", "kind", kind, "user_id", u.ID, "err", err)
	}
}
