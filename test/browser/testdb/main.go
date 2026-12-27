// Command testdb creates and drops an isolated database for the browser suite using TEST_DATABASE_URL.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: testdb create | testdb drop <name>")
	}
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		log.Fatal("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close(ctx)
	switch os.Args[1] {
	case "create":
		var b [6]byte
		if _, err := rand.Read(b[:]); err != nil {
			log.Fatal(err)
		}
		name := "chaski_browser_" + hex.EncodeToString(b[:])
		ident := pgx.Identifier{name}.Sanitize()
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
			log.Fatal(err)
		}
		u, err := url.Parse(admin)
		if err != nil {
			log.Fatal(err)
		}
		u.Path = "/" + name
		fmt.Println(u.String())
	case "drop":
		if len(os.Args) != 3 {
			log.Fatal("usage: testdb drop <name>")
		}
		name := strings.TrimSpace(os.Args[2])
		ident := pgx.Identifier{name}.Sanitize()
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatal("usage: testdb create | testdb drop <name>")
	}
}
