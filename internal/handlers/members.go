package handlers

import (
	"context"
	"log/slog"
	"time"

	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/storage"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Members struct {
	Store  *storage.Store
	ChatID int64
	Logger *slog.Logger
}

func (m *Members) OnChatMember(ctx context.Context, _ *bot.Bot, update *models.Update) {
	cmu := update.ChatMember
	if cmu == nil || cmu.Chat.ID != m.ChatID {
		return
	}
	user := chatMemberUser(cmu.NewChatMember)
	if user == nil || user.IsBot {
		return
	}

	oldActive := isActiveMember(cmu.OldChatMember)
	newActive := isActiveMember(cmu.NewChatMember)
	now := time.Now()

	switch {
	case !oldActive && newActive:
		sm := storage.Member{UserID: user.ID, Username: user.Username, FirstName: user.FirstName}
		if err := m.Store.Seed(ctx, sm, now); err != nil {
			m.Logger.Warn("seed on join failed", "user_id", user.ID, "err", err)
		}
	case oldActive && !newActive:
		if err := m.Store.MarkLeft(ctx, user.ID); err != nil {
			m.Logger.Warn("mark left failed", "user_id", user.ID, "err", err)
		}
	}
}

func isActiveMember(cm models.ChatMember) bool {
	switch cm.Type {
	case models.ChatMemberTypeOwner, models.ChatMemberTypeAdministrator, models.ChatMemberTypeMember:
		return true
	case models.ChatMemberTypeRestricted:
		if cm.Restricted != nil {
			return cm.Restricted.IsMember
		}
	}
	return false
}

// chatMemberUser unwraps the User from the ChatMember tagged union.
// Note: Administrator.User is value-typed while every other variant is pointer-typed.
func chatMemberUser(cm models.ChatMember) *models.User {
	switch cm.Type {
	case models.ChatMemberTypeOwner:
		if cm.Owner != nil {
			return cm.Owner.User
		}
	case models.ChatMemberTypeAdministrator:
		if cm.Administrator != nil {
			u := cm.Administrator.User
			return &u
		}
	case models.ChatMemberTypeMember:
		if cm.Member != nil {
			return cm.Member.User
		}
	case models.ChatMemberTypeRestricted:
		if cm.Restricted != nil {
			return cm.Restricted.User
		}
	case models.ChatMemberTypeLeft:
		if cm.Left != nil {
			return cm.Left.User
		}
	case models.ChatMemberTypeBanned:
		if cm.Banned != nil {
			return cm.Banned.User
		}
	}
	return nil
}
