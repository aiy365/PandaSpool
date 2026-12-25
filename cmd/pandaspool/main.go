package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"pandaspool/internal/server"
	"pandaspool/internal/store"
)

func main() {
	dataDir := env("PRINTPILOT_DATA_DIR", "./data")
	if len(os.Args) >= 2 && os.Args[1] == "reset-admin" {
		if len(os.Args) < 3 || len(os.Args[2]) < 6 {
			fmt.Fprintln(os.Stderr, "用法: pandaspool reset-admin <新密码（至少6位）>")
			os.Exit(1)
		}
		st, err := store.Open(dataDir)
		if err != nil {
			log.Fatal(err)
		}
		defer st.Close()
		user := st.AdminUsername()
		if user == "" {
			user = "admin"
		}
		if err := st.SetAdmin(user, os.Args[2]); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("已重置管理员 %s 的密码（data=%s）\n", user, dataDir)
		return
	}

	listen := env("PRINTPILOT_LISTEN", "127.0.0.1:8088")
	srv, err := server.New(dataDir, listen)
	if err != nil {
		log.Fatal(err)
	}
	go func() {
		log.Printf("pandaspool listening on http://%s  data=%s", listen, dataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
	_ = srv.Close()
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
