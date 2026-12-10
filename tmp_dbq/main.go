package main

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

func main() {
	dsn := os.Getenv("SQL_DSN")
	if !strings.Contains(dsn, "timeout=") {
		if strings.Contains(dsn, "?") {
			dsn += "&timeout=8s&readTimeout=25s&writeTimeout=25s"
		} else {
			dsn += "?timeout=8s&readTimeout=25s&writeTimeout=25s"
		}
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		fmt.Println("open:", err)
		os.Exit(1)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(20 * time.Second)

	sqlText := os.Args[1]
	rows, err := db.Query(sqlText)
	if err != nil {
		fmt.Println("ERR:", err)
		os.Exit(2)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	fmt.Println(strings.Join(cols, " | "))
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			fmt.Println("scan:", err)
			continue
		}
		out := make([]string, len(cols))
		for i, v := range vals {
			s := fmt.Sprint(v)
			if b, ok := v.([]byte); ok {
				s = string(b)
			}
			if len(s) > 200 {
				s = s[:200] + "…"
			}
			out[i] = s
		}
		fmt.Println(strings.Join(out, " | "))
	}
	if err := rows.Err(); err != nil {
		fmt.Println("rows err:", err)
	}
}
