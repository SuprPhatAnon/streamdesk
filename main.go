package main

import (
	"context"
	"embed"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed web/*
var assets embed.FS

func main() {
	addr := flag.String("listen", "127.0.0.1:8095", "loopback address to listen on")
	data := flag.String("data", "data", "private persistent data directory")
	setPassword := flag.Bool("set-admin-password", false, "set dashboard password from stdin, store only its hash, and exit")
	publicURL := flag.String("public-url", "", "HTTPS dashboard origin behind a private-network proxy")
	webhookURL := flag.String("webhook-url", "", "public HTTPS EventSub callback ending in /eventsub")
	webhookAddr := flag.String("webhook-listen", "127.0.0.1:8097", "loopback webhook listener")
	ttsURL := flag.String("tts-url", "", "loopback Piper HTTP origin (optional)")
	flag.Parse()
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		log.Fatal("listen must be a loopback IP address and port")
	}
	dir, err := filepath.Abs(*data)
	if err != nil {
		log.Fatal("invalid data directory")
	}
	if *setPassword {
		b, e := io.ReadAll(io.LimitReader(os.Stdin, 1026))
		if e != nil {
			log.Fatal("Cannot read dashboard password")
		}
		if e := setDashboardPassword(dir, strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")); e != nil {
			log.Fatal(e)
		}
		return
	}
	a, err := newApp(dir, *addr)
	if err != nil {
		log.Fatal(err)
	}
	if *ttsURL != "" {
		u, err := url.Parse(*ttsURL)
		if err != nil || u.Scheme != "http" || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			log.Fatal("tts-url must be a loopback HTTP origin")
		}
		a.ttsURL = strings.TrimRight(*ttsURL, "/")
	}
	if *publicURL != "" {
		if err := a.setupHosting(*publicURL); err != nil {
			log.Fatal(err)
		}
	}
	if *webhookURL != "" {
		host, _, e := net.SplitHostPort(*webhookAddr)
		if e != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			log.Fatal("webhook listener must use a loopback IP")
		}
		if err := a.setupWebhook(*webhookURL); err != nil {
			log.Fatal(err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if a.webhookURL != "" {
		webhook := &http.Server{Addr: *webhookAddr, Handler: a.webhookRoutes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
		go func() {
			<-ctx.Done()
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			webhook.Shutdown(c)
		}()
		go func() {
			if err := webhook.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatal("Webhook listener failed")
			}
		}()
	}
	go a.runTwitch(ctx)
	go a.runOBS(ctx)
	go a.runAds(ctx)
	go a.runAdWarnings(ctx)
	go a.runEmotes(ctx)
	go a.runChatMode(ctx)
	go a.runRewardGroups(ctx)
	go a.runPredictions(ctx)
	go a.runShoutouts(ctx)
	go a.runGarden(ctx)
	go a.runNumberGame(ctx)
	server := &http.Server{Addr: *addr, Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(c)
	}()
	log.Printf("Streamdesk management: http://%s/ — overlay: http://%s/overlay", *addr, *addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
