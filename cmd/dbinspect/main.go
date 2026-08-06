package main

import (
	"database/sql"
	"fmt"
	"os"

	_ "modernc.org/sqlite"
)

func main() {
	db, err := sql.Open("sqlite", "file:"+os.Args[1])
	if err != nil {
		fmt.Println("err:", err)
		return
	}
	defer db.Close()
	rows, _ := db.Query("SELECT id, name, protocol, params_json FROM nodes LIMIT 3")
	for rows.Next() {
		var id int
		var name, proto, params string
		rows.Scan(&id, &name, &proto, &params)
		fmt.Printf("id=%d name=%s proto=%s params=%s\n\n", id, name, proto, params)
	}
}
