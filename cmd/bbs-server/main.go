package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dialup-bbs/internal/bbs"
	"dialup-bbs/internal/chat"
	"dialup-bbs/internal/config"
	"dialup-bbs/internal/moderation"
	"dialup-bbs/internal/sshserver"
	"dialup-bbs/internal/store"
)

func main() {
	auditExport := flag.Bool("audit-export", false, "decrypt and print stored audit logs offline, then exit")
	auditPostID := flag.Int64("audit-post-id", 0, "optional post/target ID filter for --audit-export")
	auditLimit := flag.Int("audit-limit", 50, "maximum audit log rows to print with --audit-export")
	flag.Parse()

	cfg := config.Load()

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("sqlite open error: %v", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Printf("sqlite close error: %v", err)
		}
	}()

	if *auditExport {
		runAuditExport(st, cfg.AuditEncKey, *auditPostID, *auditLimit)
		return
	}

	if cfg.IPHashSecret == "dev-secret-change-me" || cfg.IPHashSecret == "change-this-to-a-random-secret-key" {
		log.Println("[WARN] BBS_IP_HASH_SECRET is using a default placeholder; set a random secret in .env for production.")
	}

	var auditCipher *moderation.AuditCipher
	if cfg.AuditLogEnabled {
		if cfg.AuditEncKey == "" {
			log.Println("[WARN] BBS_AUDIT_LOG_ENABLED=true but BBS_AUDIT_ENC_KEY is empty; audit logging stays disabled.")
		} else {
			c, err := moderation.NewAuditCipher(cfg.AuditEncKey)
			if err != nil {
				log.Fatalf("audit cipher error: %v", err)
			}
			auditCipher = c
			if purged, err := st.PurgeExpiredAuditLogs(cfg.AuditRetentionDays); err == nil && purged > 0 {
				log.Printf("Purged %d expired audit log rows (retention=%dd)", purged, cfg.AuditRetentionDays)
			}
			log.Printf("Encrypted audit logging enabled (retention=%d days)", cfg.AuditRetentionDays)
		}
	}

	hostKey, err := sshserver.LoadOrCreateHostKey(cfg.HostKeyPath)
	if err != nil {
		log.Fatalf("host key error: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if auditCipher != nil {
		go runAuditPurgeLoop(ctx, st, cfg.AuditRetentionDays)
	}

	hub := chat.NewHub()
	go hub.Run(ctx)

	limiter := moderation.NewRateLimiter()
	authGuard := moderation.NewAuthGuard(time.Second)
	app := bbs.NewApp(st, hub, limiter, bbs.Options{
		ReportThreshold:    cfg.ReportThreshold,
		BanHours:           cfg.BanHours,
		IntroDelay:         220 * time.Millisecond,
		AdminUsers:         cfg.AdminUsers,
		OperatorContact:    cfg.OperatorContact,
		AuditCipher:        auditCipher,
		AuditRetentionDays: cfg.AuditRetentionDays,
		AuthGuard:          authGuard,
		AuthBackoffEnabled: true,
		DefaultLang:        cfg.DefaultLang,
	})
	srv := sshserver.NewServer(cfg.Addr, hostKey, cfg.IPHashSecret, app.HandleSession)
	srv.SetMaxConnsPerIP(cfg.MaxConnsPerIP)

	addr, err := srv.Listen()
	if err != nil {
		log.Fatalf("listen error: %v", err)
	}

	port := "2222"
	if tcpAddr, ok := addr.(*net.TCPAddr); ok {
		port = fmt.Sprintf("%d", tcpAddr.Port)
	}

	log.Printf("dialup-bbs listening on %s (db=%s)", addr.String(), cfg.DBPath)
	log.Printf("Connect via SSH: ssh -p %s localhost", port)

	if err := srv.Serve(ctx); err != nil {
		log.Fatalf("server error: %v", err)
	}
	log.Println("dialup-bbs stopped.")
}

func runAuditPurgeLoop(ctx context.Context, st *store.Store, retentionDays int) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if purged, err := st.PurgeExpiredAuditLogs(retentionDays); err == nil && purged > 0 {
				log.Printf("Purged %d expired audit log rows", purged)
			}
		}
	}
}

func runAuditExport(st *store.Store, encKey string, targetID int64, limit int) {
	cipher, err := moderation.NewAuditCipher(encKey)
	if err != nil {
		log.Fatalf("BBS_AUDIT_ENC_KEY is required for --audit-export: %v", err)
	}

	logs, err := st.ListAuditLogs("", targetID, limit)
	if err != nil {
		log.Fatalf("list audit logs: %v", err)
	}
	if len(logs) == 0 {
		fmt.Println("No matching audit logs.")
		return
	}
	for _, entry := range logs {
		ip, decErr := cipher.Decrypt(entry.EncryptedIP)
		if decErr != nil {
			ip = "<decrypt-error>"
		}
		fmt.Printf("[%s] id=%d event=%s target=%s:%d actor=%s ip=%s port=%s\n",
			entry.CreatedAt.Format("2006-01-02 15:04:05"),
			entry.ID,
			entry.EventType,
			entry.TargetType,
			entry.TargetID,
			entry.ActorNick,
			ip,
			entry.ClientPort,
		)
	}
}
