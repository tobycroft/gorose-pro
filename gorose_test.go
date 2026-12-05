package gorose

import (
	_ "github.com/mattn/go-sqlite3"
)

func initDB() *Engin {
	e, err := Open(&Config{Driver: "sqlite3", Dsn: "./db.sqlite"})

	if err != nil {
		panic(err.Error())
	}

	e.TagName("orm")
	e.IgnoreName("ignore")

	initTable(e)

	return e
}

// initTable 建表并保证种子数据存在。
// 不能用 CREATE TABLE 的 RowsAffected 判断是否首次建表(sqlite 下恒为 0),
// 否则 CI 的全新库永远灌不到数据, 依赖 uid=3 的用例会失败。
// 这里用带固定 uid 的 INSERT OR IGNORE, 既幂等又不依赖自增序列的当前值。
func initTable(e *Engin) {
	var sql = `CREATE TABLE IF NOT EXISTS "users" (
	 "uid" INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
	 "name" TEXT NOT NULL default "",
	 "age" integer NOT NULL default 0
)`
	var s = e.NewSession()

	if _, err := s.Execute(sql); err != nil {
		panic(err.Error())
	}

	if _, err := s.Execute(
		"insert or ignore into users(uid,name,age) VALUES(?,?,?),(?,?,?),(?,?,?)",
		1, "fizz", 18, 2, "gorose", 19, 3, "fizzday", 20); err != nil {
		panic(err.Error())
	}
}
