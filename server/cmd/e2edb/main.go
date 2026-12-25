package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

var validDBName = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

func main() {
	action := flag.String("action", "", "create or drop")
	adminURL := flag.String("admin-url", "", "PostgreSQL admin connection URL")
	dbName := flag.String("db", "", "database name")
	flag.Parse()

	if *adminURL == "" || *dbName == "" || (*action != "create" && *action != "drop") {
		fmt.Fprintln(os.Stderr, "usage: e2edb -action create|drop -admin-url URL -db NAME")
		os.Exit(2)
	}
	if !validDBName.MatchString(*dbName) {
		fmt.Fprintf(os.Stderr, "invalid database name %q\n", *dbName)
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, *adminURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect postgres: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	switch *action {
	case "create":
		if _, err := conn.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s", *dbName)); err != nil {
			fmt.Fprintf(os.Stderr, "create database %s: %v\n", *dbName, err)
			os.Exit(1)
		}
	case "drop":
		_, _ = conn.Exec(ctx,
			`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()`,
			*dbName,
		)
		if _, err := conn.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s", *dbName)); err != nil {
			fmt.Fprintf(os.Stderr, "drop database %s: %v\n", *dbName, err)
			os.Exit(1)
		}
	}
}
