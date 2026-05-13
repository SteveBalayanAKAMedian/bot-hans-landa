package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/config"
	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/engagement"
	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/handlers"
	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/storage"
	"github.com/SteveBalayanAKAMedian/bot-hans-landa/internal/sweep"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("config load failed", "err", err)
		os.Exit(1)
	}

	store, err := storage.Open(cfg.DBPath)
	if err != nil {
		logger.Error("storage open failed", "err", err)
		os.Exit(1)
	}
	defer store.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	activity := &handlers.Activity{Store: store, ChatID: cfg.ChatID, Logger: logger}
	members := &handlers.Members{Store: store, ChatID: cfg.ChatID, Logger: logger}
	admin := &handlers.Admin{Store: store, Cfg: cfg, Logger: logger}
	sweeper := sweep.New(store, cfg, logger)
	eng := engagement.New(store, cfg, logger)

	dispatch := func(ctx context.Context, b *bot.Bot, u *models.Update) {
		switch {
		case u.Message != nil:
			activity.OnMessage(ctx, b, u)
		case u.MessageReaction != nil:
			activity.OnReaction(ctx, b, u)
		case u.PollAnswer != nil:
			activity.OnPollAnswer(ctx, b, u)
		case u.ChatMember != nil:
			members.OnChatMember(ctx, b, u)
		}
	}

	opts := []bot.Option{
		bot.WithDefaultHandler(dispatch),
		bot.WithAllowedUpdates(bot.AllowedUpdates{
			models.AllowedUpdateMessage,
			models.AllowedUpdateMessageReaction,
			models.AllowedUpdateCallbackQuery,
			models.AllowedUpdatePollAnswer,
			models.AllowedUpdateChatMember,
			models.AllowedUpdateMyChatMember,
		}),
	}

	b, err := bot.New(cfg.Token, opts...)
	if err != nil {
		logger.Error("bot init failed", "err", err)
		os.Exit(1)
	}

	b.RegisterHandler(bot.HandlerTypeMessageText, "/start", bot.MatchTypeCommand, admin.HandleStart)
	b.RegisterHandler(bot.HandlerTypeMessageText, "/status", bot.MatchTypeCommand, admin.HandleStatus)
	b.RegisterHandler(bot.HandlerTypeMessageText, "/spare", bot.MatchTypeCommand, admin.HandleSpare)
	b.RegisterHandler(bot.HandlerTypeMessageText, "/unspare", bot.MatchTypeCommand, admin.HandleUnspare)
	b.RegisterHandler(bot.HandlerTypeMessageText, "/sparelist", bot.MatchTypeCommand, admin.HandleSpareList)

	b.RegisterHandler(bot.HandlerTypeCallbackQueryData, "kick:", bot.MatchTypePrefix, sweeper.HandleKick)
	b.RegisterHandler(bot.HandlerTypeCallbackQueryData, "skip:", bot.MatchTypePrefix, sweeper.HandleSkip)
	b.RegisterHandler(bot.HandlerTypeCallbackQueryData, "eng:", bot.MatchTypePrefix, eng.HandleCallback)

	go sweeper.Run(ctx, b)
	go eng.Run(ctx, b)

	logger.Info("starting bot", "chat_id", cfg.ChatID, "admin_user_id", cfg.AdminUserID)
	b.Start(ctx)
	logger.Info("bot stopped")
}
