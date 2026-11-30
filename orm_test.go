package gorose

import (
	"strings"
	"testing"
)

func DB() IOrm {
	return initDB().NewOrm()
}
func TestMysqlIdentifierInjection(t *testing.T) {
	payload := "uid` = 1 OR 1=1 --"
	tests := []struct {
		name     string
		run      func(*Orm)
		want     string
		wantArgs int
	}{
		{
			name: "where field",
			run: func(o *Orm) {
				o.Where(payload, 1)
			},
			want:     "`uid`` = 1 OR 1=1 --` = ?",
			wantArgs: 1,
		},
		{
			name: "where map key",
			run: func(o *Orm) {
				o.Where(Data{payload: 1})
			},
			want:     "`uid`` = 1 OR 1=1 --`=?",
			wantArgs: 1,
		},
		{
			name: "update map key",
			run: func(o *Orm) {
				o.Force().Data(Data{payload: 1})
			},
			want:     "`uid`` = 1 OR 1=1 --` = ?",
			wantArgs: 1,
		},
		{
			name: "table",
			run: func(o *Orm) {
				o.table = "users` WHERE 1=1 --"
			},
			want: "FROM `users`` WHERE 1=1 --`",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := newVectorOrm(t)
			o.table = "users"
			tt.run(o)
			operType := "select"
			if tt.name == "update map key" {
				operType = "update"
			}
			var sqlStr string
			var args []interface{}
			var err error
			if operType == "select" {
				sqlStr, args, err = NewBuilderMysql().BuildQuery(o)
			} else {
				sqlStr, args, err = NewBuilderMysql().BuildExecute(o, operType)
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(sqlStr, tt.want) {
				t.Fatalf("SQL 未安全引用标识符: %s", sqlStr)
			}
			if len(args) != tt.wantArgs {
				t.Fatalf("绑定参数数量错误: %v", args)
			}
			if tt.wantArgs > 0 && args[0] != 1 {
				t.Fatalf("绑定参数错误: %v", args)
			}
		})
	}
}

func TestMysqlStructuredJoinInjection(t *testing.T) {
	o := newVectorOrm(t)
	o.table = "users"
	o.Join("profiles p", "p.uid` OR 1=1 --", "=", "p.user_id")
	sqlStr, _, err := NewBuilderMysql().BuildQuery(o)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sqlStr, "INNER JOIN `profiles` AS `p` ON") ||
		!strings.Contains(sqlStr, "`p.uid`` OR 1=1 --` = `p`.`user_id`") {
		t.Fatalf("Join 字段未安全引用: %s", sqlStr)
	}
}

func TestIncrementRejectsInjection(t *testing.T) {
	o := newVectorOrm(t)
	o.table = "users"
	if _, err := o.Where("uid", 1).Increment("age", "1, uid=2"); err == nil {
		t.Fatal("Increment 接受了非数值步长")
	}
	if _, err := o.Where("uid", 1).Increment("age", 1, "="); err == nil {
		t.Fatal("Increment 接受了非法运算符")
	}
	if _, err := o.Where("uid", 1).Increment("age` OR 1=1 --", 1); err == nil {
		t.Fatal("Increment 接受了非法字段名")
	}
}

func TestWhereNullHelpersQuoteIdentifiers(t *testing.T) {
	o := newVectorOrm(t)
	o.table = "users"
	o.WhereNull("deleted_at` OR 1=1 --")
	sqlStr, args, err := NewBuilderMysql().BuildQuery(o)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(sqlStr), "`deleted_at`` or 1=1 --` is null") {
		t.Fatalf("WhereNull 未安全引用字段: %s", sqlStr)
	}
	if len(args) != 0 {
		t.Fatalf("WhereNull 不应绑定参数: %v", args)
	}
}

func TestMysqlIdentifierQuotingCompatibility(t *testing.T) {
	quote := NewBuilderMysql().AddFieldQuotes
	balancedPayload := "`uid` = `1`"
	tests := []struct {
		input string
		want  string
	}{
		{input: "uid", want: "`uid`"},
		{input: "users.uid", want: "`users`.`uid`"},
		{input: "users.*", want: "`users`.*"},
		{input: "`date`", want: "`date`"},
		{input: "`user``name`", want: "`user``name`"},
		{input: balancedPayload, want: "`" + strings.ReplaceAll(balancedPayload, "`", "``") + "`"},
	}
	for _, tt := range tests {
		if got := quote(tt.input); got != tt.want {
			t.Errorf("AddFieldQuotes(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestMysqlTableReferenceCompatibility(t *testing.T) {
	quote := NewBuilderMysql().AddFieldQuotes
	tests := []struct {
		input string
		raw   bool
		want  string
	}{
		{input: "users", want: "`users`"},
		{input: "users u", want: "`users` AS `u`"},
		{input: "users AS u", want: "`users` AS `u`"},
		{input: "`user table` u", want: "`user table` AS `u`"},
		{input: "(SELECT 1) u", raw: true, want: "(SELECT 1) u"},
		{input: "users` WHERE 1=1 --", want: "`users`` WHERE 1=1 --`"},
	}
	for _, tt := range tests {
		if got := quoteTableReference(tt.input, quote, tt.raw); got != tt.want {
			t.Errorf("quoteTableReference(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestMysqlSubQueryQuotesAlias(t *testing.T) {
	o := newVectorOrm(t)
	payload := "u`; DROP TABLE users; --"
	o.SubQuery("SELECT 1", "AS "+payload, nil)
	sqlStr, _, err := o.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	wantAlias := "`" + strings.ReplaceAll(payload, "`", "``") + "`"
	if !strings.Contains(sqlStr, "FROM (SELECT 1) "+wantAlias) {
		t.Fatalf("SubQuery alias 未安全引用: %s", sqlStr)
	}

	o = newVectorOrm(t)
	o.SubQuery("SELECT 1", "", nil)
	sqlStr, _, err = o.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(sqlStr, "FROM (SELECT 1)") {
		t.Fatalf("空 SubQuery alias 生成了无效标识符: %s", sqlStr)
	}
}

func TestIncrementBindsNumericStep(t *testing.T) {
	if !validIdentifier("users.age") {
		t.Fatal("Increment 应兼容合法的限定字段名")
	}
	if validIdentifier("users.*") || validIdentifier("users.`age` OR 1=1 --") {
		t.Fatal("Increment 接受了非法字段名")
	}
	o := newVectorOrm(t)
	t.Cleanup(o.Close)
	if _, err := o.Execute("CREATE TABLE users (uid INTEGER PRIMARY KEY, age INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Execute("INSERT INTO users (uid, age) VALUES (1, 3), (2, 10)"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Table("users").Where("uid", 1).Increment("age", 2); err != nil {
		t.Fatal(err)
	}
	builder := newVectorOrm(t)
	builder.Table("users").Where("uid", 1).Force().Data(Data{"age": incrementExpression{operator: "+", value: 2}})
	sqlStr, args, err := builder.BuildSql("update")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sqlStr, "SET `age` = `age` + ?") || len(args) != 2 || New(args[0]).Int64() != 2 {
		t.Fatalf("Increment 步长未使用参数绑定: %s %v", sqlStr, args)
	}
	row, err := o.Table("users").Fields("age").Where("uid", 1).First()
	if err != nil {
		t.Fatal(err)
	}
	if got := New(row["age"]).Int64(); got != 5 {
		t.Fatalf("Increment 结果错误: %v", row)
	}
	if _, err := o.Table("users").Where("uid", 1).Increment("age", "1, uid=2"); err == nil || !strings.Contains(err.Error(), "步长") {
		t.Fatalf("Increment 未拒绝非数值步长: %v", err)
	}
	if _, err := o.Table("users").Where("uid", 1).Increment("age", 1, "="); err == nil || !strings.Contains(err.Error(), "运算符") {
		t.Fatalf("Increment 未拒绝非法运算符: %v", err)
	}
	if _, err := o.Table("users").Where("uid", 1).Increment("age` OR 1=1 --", 1); err == nil || !strings.Contains(err.Error(), "字段名") {
		t.Fatalf("Increment 未拒绝非法字段名: %v", err)
	}
}

func TestSavepointNameIsQuoted(t *testing.T) {
	o := newVectorOrm(t)
	t.Cleanup(o.Close)
	ses := o.GetISession().(*Session)
	if _, err := ses.Execute("CREATE TABLE users (uid INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if _, err := ses.Execute("INSERT INTO users (uid) VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	if err := ses.Begin(); err != nil {
		t.Fatal(err)
	}
	if _, err := ses.Execute("INSERT INTO users (uid) VALUES (2)"); err != nil {
		t.Fatal(err)
	}
	payload := "sp`; DROP TABLE users; --"
	if err := ses.SavePoint(payload); err != nil {
		t.Fatal(err)
	}
	if _, err := ses.Execute("INSERT INTO users (uid) VALUES (3)"); err != nil {
		t.Fatal(err)
	}
	if err := ses.RollbackTo(payload); err != nil {
		t.Fatal(err)
	}
	if err := ses.Commit(); err != nil {
		t.Fatal(err)
	}
	rows, err := ses.Query("SELECT uid FROM users ORDER BY uid")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("Savepoint 隔离失效: %v", rows)
	}
}

func TestExecuteRejectsShortSQLWithoutPanic(t *testing.T) {
	o := newVectorOrm(t)
	t.Cleanup(o.Close)
	for _, sqlStr := range []string{"", " ", "x", "select"} {
		if _, err := o.GetISession().Execute(sqlStr); err == nil {
			t.Fatalf("Execute 接受了过短 SQL: %q", sqlStr)
		}
	}
	if _, err := o.GetISession().Execute("\tselect 1"); err == nil {
		t.Fatal("Execute 接受了带前导空白的 SELECT")
	}
}

func TestMysqlAggregateAndColumnQuoteFields(t *testing.T) {
	o := newVectorOrm(t)
	t.Cleanup(o.Close)
	payload := "amount) FROM users WHERE 1=1 -- "
	want := "`" + strings.ReplaceAll(strings.TrimSpace(payload), "`", "``") + "`"
	if got := o.quoteAggregateField(payload); got != want {
		t.Fatalf("聚合字段未安全引用: %q", got)
	}
	if got := o.quoteAggregateField("DISTINCT amount"); got != "DISTINCT `amount`" {
		t.Fatalf("DISTINCT 聚合字段未安全引用: %q", got)
	}
	if _, err := o.Execute("CREATE TABLE users (uid INTEGER, amount INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Execute("INSERT INTO users (uid, amount) VALUES (1, 2), (1, 3), (2, 3)"); err != nil {
		t.Fatal(err)
	}
	sum, err := o.Table("users").Where("uid", 1).Sum("amount")
	if err != nil {
		t.Fatal(err)
	}
	if New(sum).Int64() != 5 {
		t.Fatalf("Sum 结果错误: %v", sum)
	}
	o.Reset()
	values, err := o.Table("users").Column("amount")
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 3 {
		t.Fatalf("Column 结果错误: %v", values)
	}
	if _, err := o.Table("users").Column(payload); err == nil {
		t.Fatal("Column 接受了注入字段")
	}
}

func TestSubQueryStateResetsOnReuse(t *testing.T) {
	payload := "users` WHERE 1=1 -- "
	o := newVectorOrm(t)
	o.SubQuery("SELECT 1", "s", nil).Table(payload)
	sqlStr, _, err := o.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sqlStr, "FROM `users`` WHERE 1=1 -- `") || strings.Contains(sqlStr, "FROM (SELECT 1)") {
		t.Fatalf("Table 覆盖后仍保留子查询原始 SQL 状态: %s", sqlStr)
	}

	o = newVectorOrm(t)
	o.SubQuery("SELECT 1", "s", nil).Reset().Table("users")
	sqlStr, _, err = o.BuildSql()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(sqlStr, "FROM `users`") {
		t.Fatalf("Reset 后仍保留子查询原始 SQL 状态: %s", sqlStr)
	}
}

func TestMalformedInputsReturnErrors(t *testing.T) {
	o := newVectorOrm(t)
	o.table = "users"
	o.WhereOr([]interface{}{})
	if _, _, err := NewBuilderMysql().BuildQuery(o); err == nil {
		t.Fatal("空 Where 数组未返回错误")
	}

	o = newVectorOrm(t)
	o.table = "users"
	o.Where("age", "between", []interface{}{1})
	if _, _, err := NewBuilderMysql().BuildQuery(o); err == nil {
		t.Fatal("短 BETWEEN 参数未返回错误")
	}

	o = newVectorOrm(t)
	o.table = "users"
	o.Join(nil, "a.id", "=", "b.id")
	if _, _, err := NewBuilderMysql().BuildQuery(o); err == nil {
		t.Fatal("nil Join 表未返回错误")
	}

	for _, args := range [][]interface{}{
		{[]interface{}{1}},
		{[]interface{}{map[string]interface{}{"id": 1}, 2}},
		{1, 2},
		{1, "=", 2},
	} {
		o = newVectorOrm(t)
		o.table = "users"
		o.WhereOr(args...)
		if _, _, err := NewBuilderMysql().BuildQuery(o); err == nil {
			t.Fatalf("畸形 Where 参数未返回错误: %#v", args)
		}
	}
}

func TestBuildData2QuotesKeysAndHandlesEmptySlice(t *testing.T) {
	o := newVectorOrm(t)
	payload := "uid` = 1 OR 1=1 --"
	o.Force().Data(Data{payload: 1})
	builder := NewBuilderDefault(o, NewBuilderMysql())
	update, _, _ := builder.BuildData2("update")
	if !strings.Contains(update, "`uid`` = 1 OR 1=1 --`=?") {
		t.Fatalf("BuildData2 更新字段未安全引用: %s", update)
	}

	o = newVectorOrm(t)
	o.Data([]map[string]interface{}{})
	builder = NewBuilderDefault(o, NewBuilderMysql())
	update, fields, values := builder.BuildData2("insert")
	if update != "" || fields != "" || values != "" {
		t.Fatalf("空 BuildData2 切片应返回空结果: %q %q %q", update, fields, values)
	}
}

func TestNamedStringDataAndNilVectorMap(t *testing.T) {
	type namedUpdate string
	o := newVectorOrm(t)
	t.Cleanup(o.Close)
	if _, err := o.Execute("CREATE TABLE users (uid INTEGER, age INTEGER, embedding TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Execute("INSERT INTO users (uid, age) VALUES (1, 3)"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Table("users").Where("uid", 1).Data(namedUpdate("age = 5")).Update(); err != nil {
		t.Fatal(err)
	}
	o.Table("users").Where("uid", 1).Force().Data(map[string]interface{}(nil)).VecData("embedding", Vector{0.1, 0.2})
	sqlStr, args, err := o.BuildSql("update")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sqlStr, "`embedding` = ?") || len(args) != 2 {
		t.Fatalf("nil map 向量数据构造失败: %s %v", sqlStr, args)
	}
}

func TestNewOrm(t *testing.T) {
	orm := DB()
	orm.Close()
}
func TestOrm_AddFields(t *testing.T) {
	orm := DB()
	//var u = Users{}
	var fieldStmt = orm.Table("users").Fields("a").Where("m", 55)
	a, b, err := fieldStmt.AddFields("b").Where("d", 1).BuildSql()
	if err != nil {
		t.Error(err.Error())
	}
	t.Log(a, b)

	fieldStmt.Reset()
	d, e, err := fieldStmt.Fields("a").AddFields("c").Where("d", 2).BuildSql()
	if err != nil {
		t.Error(err.Error())
	}
	t.Log(d, e)
}

func TestOrm_BuildSql(t *testing.T) {
	var u = Users{
		Name: "gorose2",
		Age:  19,
	}

	//aff, err := db.Force().Data(&u)
	a, b, err := DB().Table(&u).Where("age", ">", 1).Data(&u).BuildSql("update")
	if err != nil {
		t.Error(err.Error())
	}
	t.Log(a, b)
}

func TestOrm_BuildSql_where(t *testing.T) {
	var u = Users{
		Name: "gorose2",
		Age:  19,
	}

	var db = DB()
	a, b, err := db.Table(&u).Where("age", ">", 1).Where(func() {
		db.Where("name", "like", "%fizz%").OrWhere(func() {
			db.Where("age", ">", 10).Where("uid", ">", 2)
		})
	}).Limit(2).Offset(2).BuildSql()
	if err != nil {
		t.Error(err.Error())
	}
	t.Log(a, b)
}
