package gorose

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

const (
	// DriverOracle ...
	DriverOracle = "oracle"
)

var (
	operatorOracle = []string{"=", ">", "<", "!=", "<>", ">=", "<=", "like", "not like",
		"intersect", "minus", "union", "||", "in", "not in", "between", "not between",
		"is null", "is not null"}
	// replaceReg 全局预编译正则, 避免 BuildReplace 每次调用都重新编译
	replaceReg = regexp.MustCompile(`\(([^\)]+)\)`)
)

// BuilderOracle ...
type BuilderOracle struct {
	FieldQuotesDefault
	BuilderDefault
}

// NewBuilderOracle ...
func NewBuilderOracle(o IOrm) *BuilderOracle {
	//onceBuilderDefault.Do(func() {
	//	builderOracle = new(BuilderOracle)
	//	builderOracle.operator = operatorOracle
	//})
	builderOracle := new(BuilderOracle)
	builderOracle.operator = operatorOracle
	builderOracle.IOrm = o
	// 每次使用的时候, 重置为0, 方便pg的占位符使用
	builderOracle.placeholder = 0
	// current 指向自身, 使向量等辅助方法能取到 oracle 的 :N 占位符与引号规则
	builderOracle.current = builderOracle

	return builderOracle
}

func init() {
	var builder = &BuilderOracle{}
	NewBuilderDriver().Register(DriverOracle, NewBuilderOracle(builder))
}

// Clone : a new obj
func (b *BuilderOracle) Clone() IBuilder {
	return &BuilderOracle{}
}

// SetDriver 设置驱动, 方便获取占位符使用
func (b *BuilderOracle) SetDriver(dr string) *BuilderOracle {
	b.driver = dr
	return b
}

// AddFieldQuotes Oracle 使用双引号引用标识符, 不能沿用默认的反引号
func (b *BuilderOracle) AddFieldQuotes(field string) string {
	return b.AddFieldQuotesOracle(field)
}

// GetPlaceholder 获取占位符
func (b *BuilderOracle) GetPlaceholder() (phstr string) {
	// builder 为单次构建的临时对象, 无并发访问, 无需加锁
	b.placeholder++
	phstr = ":" + strconv.Itoa(b.placeholder)
	return
}

// BuildQueryOra ...
func (b *BuilderOracle) BuildQueryOra() (sqlStr string, args []interface{}, err error) {
	//b.IOrm = o
	if err = validateSQLFragments(
		"fields", strings.Join(b.IOrm.GetFields(), ","),
		"group", b.IOrm.GetGroup(),
		"having", b.IOrm.GetHaving(),
		"order", b.IOrm.GetOrder(),
	); err != nil {
		b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
		return
	}
	join, err := b.BuildJoin()
	if err != nil {
		b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
		return
	}
	where, err := b.BuildWhere()
	if err != nil {
		b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
		return
	}
	// 向量距离过滤条件(WhereVectorDistance), 绑定参数紧跟 where 之后
	vectorWhere, err := b.buildVectorWheres()
	if err != nil {
		b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
		return
	}
	if vectorWhere != "" {
		if where == "" {
			where = " WHERE " + vectorWhere
		} else {
			where += " AND " + vectorWhere
		}
	}
	// 向量距离排序(OrderVector), 与 Order() 合并
	orderStr := b.BuildOrder()
	vectorOrder, err := b.buildVectorOrders()
	if err != nil {
		b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
		return
	}
	if vectorOrder != "" {
		if orderStr == "" {
			orderStr = " ORDER BY " + vectorOrder
		} else {
			orderStr += ", " + vectorOrder
		}
	}

	if len(b.GetJoin()) > 0 {
		b.GetFields()
	}

	// 默认情况
	fieldsStr := b.BuildFields()
	tableName := b.BuildTable()
	sqlStr = fmt.Sprintf("SELECT %s%s FROM %s%s%s%s%s%s%s", b.BuildDistinct(), fieldsStr,
		tableName, join, where, b.BuildLimit(), b.BuildGroup(), b.BuildHaving(), orderStr)
	//fmt.Println("sqlstr1", sqlStr)
	// 批量取数据需嵌套写法
	if b.GetLimit() > 0 {
		aliasNameA := "tabA"
		aliasNameB := "tabB"
		page := b.GetOffset()/b.GetLimit() + 1
		startRow := (page-1)*b.GetLimit() + 1
		endRow := page*b.GetLimit() + 1

		//if fieldsStr == "*" {
		//	fieldsStr = b.AddFieldQuotesOracle(b.GetTable()) + ".*, rownum r"
		//} else {
		//	if b.GetGroup() == "" {
		//		fieldsStr = fieldsStr + ", rownum r"
		//	}
		//}

		// 没有group by需要1层嵌套， 有group by需要2层嵌套
		// 如果考虑orderby优化，还需要一层嵌套。目前未考虑
		if b.GetGroup() == "" {
			sqlStr = fmt.Sprintf("SELECT %s%s FROM %s%s%s%s", b.BuildDistinct(), fieldsStr,
				tableName, join, where, orderStr)

			//sqlStr = fmt.Sprintf("select * from (%s) %s where %s.r>=%s",
			//	sqlStr, aliasNameA, aliasNameA, strconv.Itoa(startRow))
			//fmt.Println("sqlStr2", sqlStr, where)

		} else {
			if fieldsStr == "*" {
				fieldsStr = b.AddFieldQuotesOracle(b.GetTable()) + ".*, rownum r"
			} else {
				if b.GetGroup() == "" {
					fieldsStr = fieldsStr + ", rownum r"
				}
			}

			sqlStr = fmt.Sprintf("SELECT %s%s FROM %s%s%s%s%s%s GROUP BY ROWNUM", b.BuildDistinct(), fieldsStr,
				tableName, join, where, b.BuildGroup(), b.BuildHaving(), orderStr)

			sqlStr = fmt.Sprintf(
				"select * from (select %s, rownum r from (%s) %s where rownum<%s ) %s where %s.r>=%s",
				aliasNameA+".*", sqlStr, aliasNameA, strconv.Itoa(endRow), aliasNameB, aliasNameB,
				strconv.Itoa(startRow))
		}
	}
	//fmt.Println("final",sqlStr)
	//args = b.bindParams
	args = b.IOrm.GetBindValues()
	return
}

// BuildExecuteOra ...
func (b *BuilderOracle) BuildExecuteOra(operType string) (sqlStr string, args []interface{}, err error) {
	// insert : {"name":"fizz, "website":"fizzday.net"} or {{"name":"fizz2", "website":"www.fizzday.net"}, {"name":"fizz", "website":"fizzday.net"}}}
	// update : {"name":"fizz", "website":"fizzday.net"}
	// delete : ...
	//b.IOrm = o
	var update, insertkey, insertval string
	if operType != "delete" {
		if b.IOrm.GetData() == nil {
			err = errors.New("insert,update请传入数据操作")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}
		update, insertkey, insertval = b.BuildData(operType)
		// 与默认构造器保持一致: 数据解析不出任何列时必须报错,
		// 否则会拼出 INSERT INTO t () VALUES / UPDATE t SET  这类非法语句
		if update == "" && insertkey == "" {
			err = errors.New("传入数据为空")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}
	}
	where := ""
	switch operType {
	case "insert":
		sqlStr = "INSERT INTO " + b.BuildTable() + " (" + insertkey + ") VALUES " + insertval
	case "update":
		where, err = b.BuildWhere()
		if err != nil {
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}
		if where == "" && b.IOrm.GetForce() == false {
			err = errors.New("出于安全考虑, update时where条件不能为空, 如果真的不需要where条件, 请使用Force()(如: db.xxx.Force().Update())")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}
		sqlStr = "UPDATE " + b.BuildTable() + " SET " + update + where
	case "delete":
		where, err = b.BuildWhere()
		if err != nil {
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}
		if where == "" && b.IOrm.GetForce() == false {
			err = errors.New("出于安全考虑, delete时where条件不能为空, 如果真的不需要where条件, 请使用Force()(如: db.xxx.Force().Delete())")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}
		sqlStr = "DELETE FROM " + b.BuildTable() + where
	case "replace":
		where, err = b.BuildWithoutWhere()
		if err != nil {
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}
		select_sql, on_sql, update_sql, insert_keys, insert_vals, err := b.BuildReplace(update, where)
		if err != nil {
			return "", nil, err
		}
		sqlStr = "MERGE INTO " + b.BuildTable() + " t "
		sqlStr += "USING (select " + select_sql + " FROM dual) d on (" + on_sql + ") "
		if update_sql != "" {
			sqlStr += "WHEN matched THEN UPDATE SET " + update_sql + " "
		}
		sqlStr += "WHEN NOT matched THEN INSERT (" + insert_keys + ") VALUES (" + insert_vals + ")"
	}

	args = b.IOrm.GetBindValues()
	return
}

func (b *BuilderOracle) BuildReplace(update, where string) (select_sql, on_sql, update_sql, insert_keys, insert_vals string, err error) {
	warr := make([]string, 0)
	wheres := replaceReg.FindAllString(where, -1)

	// 使用 strings.Builder 避免循环内反复 += 带来的 O(n^2) 字符串分配
	var onSQL, selSQL, updSQL, keysSQL, valsSQL strings.Builder
	for i, ws := range wheres {
		ws = strings.ReplaceAll(ws, "(", "")
		ws = strings.ReplaceAll(ws, ")", "")
		if i > 0 {
			onSQL.WriteString(" and")
		}
		warr = append(warr, b.AddFieldQuotesOracle(ws))
		onSQL.WriteString(" t.")
		onSQL.WriteString(b.AddFieldQuotesOracle(ws))
		onSQL.WriteString("=d.")
		onSQL.WriteString(b.AddFieldQuotesOracle(ws))
	}
	data1 := strings.Split(update, ",")
	for i, data := range data1 {
		// 用 SplitN 限制为 2 段: update 的值部分本身就是 :N 占位符,
		// 不会再含 "="; 若列名内含 "=" 也只切成两段, 避免 data_kv[1] 越界 panic
		data_kv := strings.SplitN(data, "=", 2)
		if len(data_kv) < 2 {
			return "", "", "", "", "", errors.New("replace 数据格式有误: " + data)
		}
		if i > 0 {
			selSQL.WriteString(",")
			keysSQL.WriteString(",")
			valsSQL.WriteString(",")
		}
		if !inArray(b.AddFieldQuotesOracle(data_kv[0]), warr) {
			if len(warr) > 0 {
				if updSQL.Len() > 0 && i > 0 {
					updSQL.WriteString(",")
				}
				updSQL.WriteString(" t.")
				updSQL.WriteString(b.AddFieldQuotesOracle(data_kv[0]))
				updSQL.WriteString("=d.")
				updSQL.WriteString(b.AddFieldQuotesOracle(data_kv[0]))
			} else {
				if i > 0 {
					onSQL.WriteString(" and")
				}
				onSQL.WriteString(" t.")
				onSQL.WriteString(b.AddFieldQuotesOracle(data_kv[0]))
				onSQL.WriteString("=d.")
				onSQL.WriteString(b.AddFieldQuotesOracle(data_kv[0]))
			}
		}
		keysSQL.WriteString(b.AddFieldQuotesOracle(data_kv[0]))
		valsSQL.WriteString("d.")
		valsSQL.WriteString(b.AddFieldQuotesOracle(data_kv[0]))
		selSQL.WriteString(data_kv[1])
		selSQL.WriteString(" ")
		selSQL.WriteString(b.AddFieldQuotesOracle(data_kv[0]))
	}
	select_sql = selSQL.String()
	on_sql = onSQL.String()
	update_sql = updSQL.String()
	insert_keys = keysSQL.String()
	insert_vals = valsSQL.String()
	return
}

// BuildData ...
func (b *BuilderOracle) BuildData(operType string) (string, string, string) {
	data := b.IOrm.GetData()
	ref := reflect.Indirect(reflect.ValueOf(data))

	switch ref.Kind() {
	case reflect.Struct:
		return b.parseData(operType, StructContent2Map(data, b.IOrm.GetExtraCols()))
	case reflect.Map:
		var tmp = []map[string]interface{}{New(data).MapStringInterface()}
		return b.parseData(operType, tmp)
	case reflect.Slice:
		switch ref.Type().Elem().Kind() {
		case reflect.Struct:
			return b.parseData(operType, StructContent2Map(data, b.IOrm.GetExtraCols()))
		case reflect.Map:
			return b.parseData(operType, New(data).SliceMapStringInterface())
		}
	}
	return "", "", ""
}

// BuildData2 ...
func (b *BuilderOracle) BuildData2(operType string) (string, string, string) {
	return b.BuilderDefault.BuildData2(operType)
}

func (b *BuilderOracle) parseData(_ string, data []map[string]interface{}) (string, string, string) {
	// insert
	var dataFields []string
	var dataValues []string
	// update or delete
	var dataObj []string

	if len(data) == 0 {
		return "", "", ""
	}
	// 复制 map, 避免向量注入与序列化改写调用方持有的 Data
	original := data
	data = make([]map[string]interface{}, len(original))
	for i, item := range original {
		if item == nil {
			data[i] = make(map[string]interface{})
			continue
		}
		cloned := make(map[string]interface{}, len(item))
		for k, v := range item {
			cloned[k] = v
		}
		data[i] = cloned
	}
	// 注入延迟合并的向量字段(VecData 作用在 struct/slice 数据上时)
	if vd := b.IOrm.GetVectorData(); len(vd) > 0 {
		for i := range data {
			for k, v := range vd {
				if _, exists := data[i][k]; !exists {
					data[i][k] = v
				}
			}
		}
	}

	// map 遍历的 key 天然唯一, 只收集一次以保证列名与占位符顺序一致
	keys := make([]string, 0, len(data[0]))
	for key := range data[0] {
		keys = append(keys, key)
		dataFields = append(dataFields, b.AddFieldQuotesOracle(key))
	}

	for _, item := range data {
		// 定义1条数据的存储
		var dataValuesSub []string
		for _, key := range keys {
			// 值与更新表达式复用同一个占位符, 避免编号错位
			placeholder := b.GetPlaceholder()
			dataValuesSub = append(dataValuesSub, placeholder)
			// 保存真正的值(向量类型按驱动序列化)
			b.IOrm.SetBindValues(vectorBindIfVector(item[key], b.driver))
			dataObj = append(dataObj, b.AddFieldQuotesOracle(key)+"="+placeholder)
		}
		dataValues = append(dataValues, "("+strings.Join(dataValuesSub, ",")+")")
	}
	return strings.Join(dataObj, ","), strings.Join(dataFields, ","), strings.Join(dataValues, ",")
}

// BuildJoin ...
func (b *BuilderOracle) BuildJoin() (s string, err error) {
	return b.BuilderDefault.BuildJoin()
}

func (b *BuilderOracle) BuildWithoutWhere() (where string, err error) {
	var beforeParseWhere = b.IOrm.GetWhere()
	where, err = b.parseWhere(b.IOrm)
	b.IOrm.SetWhere(beforeParseWhere)
	return If(where == "", "", " "+where).(string), err
}

// BuildWhere ...
func (b *BuilderOracle) BuildWhere() (where string, err error) {
	var beforeParseWhere = b.IOrm.GetWhere()
	where, err = b.parseWhere(b.IOrm)
	b.IOrm.SetWhere(beforeParseWhere)
	return If(where == "", "", " WHERE "+where).(string), err
}

func (b *BuilderOracle) BuildDistinct() (dis string) {
	return b.BuilderDefault.BuildDistinct()
}

// BuildFields ...
func (b *BuilderOracle) BuildFields() string {
	return b.BuilderDefault.BuildFields()
}

// BuildTable ...
func (b *BuilderOracle) BuildTable() string {
	return b.AddFieldQuotesOracle(b.BuilderDefault.IOrm.GetTable())
}

// BuildGroup ...
func (b *BuilderOracle) BuildGroup() string {
	return b.BuilderDefault.BuildGroup()
}

// BuildHaving ...
func (b *BuilderOracle) BuildHaving() string {
	return b.BuilderDefault.BuildHaving()
}

// BuildOrder ...
func (b *BuilderOracle) BuildOrder() string {
	return b.BuilderDefault.BuildOrder()
}

// BuildLimit ...
func (b *BuilderOracle) BuildLimit() string {
	//if b.IOrm.GetUnion() != nil {
	//	return ""
	//}

	if b.GetLimit() <= 0 {
		return ""
	}

	page := b.GetOffset()/b.GetLimit() + 1
	endRow := page*b.GetLimit() + 1

	var limitStr string
	if len(b.IOrm.GetWhere()) > 0 {
		limitStr = fmt.Sprintf(" and rownum < %d", endRow)
	} else {
		limitStr = fmt.Sprintf(" where rownum < %d", endRow)
	}
	return limitStr
}

// BuildOffset ...
func (b *BuilderOracle) BuildOffset() string {
	return ""
}

func (b *BuilderOracle) parseWhere(ormApi IOrm) (string, error) {
	// 取出所有where
	wheres := ormApi.GetWhere()
	// where解析后存放每一项的容器
	var where []string

	for _, args := range wheres {
		// and或者or条件
		var condition = args[0].(string)
		// 统计当前数组中有多少个参数
		params := args[1].([]interface{})
		paramsLength := len(params)

		switch paramsLength {
		case 4: // SubWhere专用4+1参数
			res, err := b.parseParams(params, ormApi)
			if err != nil {
				return res, err
			}
			where = append(where, condition+" "+res)

		case 3: // 常规3个参数:  {"id",">",1}
			res, err := b.parseParams(params, ormApi)
			if err != nil {
				return res, err
			}
			where = append(where, condition+" "+res)

		case 2: // 常规2个参数:  {"id",1}
			res, err := b.parseParams(params, ormApi)
			if err != nil {
				return res, err
			}
			where = append(where, condition+" "+res)
		case 1: // 二维数组或字符串
			switch paramReal := params[0].(type) {
			case string:
				where = append(where, condition+" ("+paramReal+")")
			case map[string]interface{}: // 一维数组
				var whereArr []string
				for key, val := range paramReal {
					whereArr = append(whereArr, b.AddFieldQuotesOracle(key)+"="+b.GetPlaceholder())
					b.IOrm.SetBindValues(val)
				}
				where = append(where, condition+" ("+strings.Join(whereArr, " and ")+")")
			case [][]interface{}: // 二维数组
				var whereMore []string
				for _, arr := range paramReal { // {{"a", 1}, {"id", ">", 1}}
					whereMoreLength := len(arr)
					switch whereMoreLength {
					case 3:
						res, err := b.parseParams(arr, ormApi)
						if err != nil {
							return res, err
						}
						whereMore = append(whereMore, res)
					case 2:
						res, err := b.parseParams(arr, ormApi)
						if err != nil {
							return res, err
						}
						whereMore = append(whereMore, res)
					default:
						return "", errors.New("where data format is wrong")
					}
				}
				where = append(where, condition+" ("+strings.Join(whereMore, " and ")+")")
			case func():
				// 清空where,给嵌套的where让路,复用这个节点
				ormApi.SetWhere([][]interface{}{})

				// 执行嵌套where放入Database struct
				paramReal()
				// 再解析一遍后来嵌套进去的where
				wherenested, err := b.parseWhere(ormApi)
				if err != nil {
					b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
					return "", err
				}
				// 嵌套的where放入一个括号内
				where = append(where, condition+" ("+wherenested+")")
			default:
				return "", errors.New("where data format is wrong")
			}
		default:
			// 空参数列表视为无条件, 保持 no-op
			if paramsLength == 0 {
				continue
			}
			// 参数个数不在支持范围内时必须报错, 否则条件会被静默丢弃造成越权
			return "", errors.New("where data format is wrong")
		}
	}

	// 合并where,去掉左侧的空格,and,or并返回
	return strings.TrimLeft(
		strings.TrimPrefix(
			strings.TrimPrefix(
				strings.Trim(
					strings.Join(where, " "),
					" "),
				"and"),
			"or"),
		" "), nil
}

func (b *BuilderOracle) parseParams(args []interface{}, _ IOrm) (s string, err error) {
	paramsLength := len(args)
	argsReal := args
	// 存储当前所有数据的数组
	var paramsToArr []string

	switch paramsLength {
	case 4: // SubWhere专用4+1参数
		field, fieldOK := argsReal[0].(string)
		op, opOK := argsReal[1].(string)
		conditionSQL, conditionOK := argsReal[2].(string)
		if !fieldOK || !opOK || !conditionOK || !inArray(op, b.GetOperator()) {
			err = errors.New("where parameter is wrong")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}
		// SubWhere 的条件片段无法参数化, 必须做注入边界校验
		if err = validateSQLFragment("sub where", conditionSQL); err != nil {
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}

		paramsToArr = append(paramsToArr, b.AddFieldQuotesOracle(field))
		paramsToArr = append(paramsToArr, op)
		paramsToArr = append(paramsToArr, "("+conditionSQL+")")

		for _, item := range New(argsReal[3]).Slice() {
			b.IOrm.SetBindValues(New(item).Interface())
		}

	case 3: // 常规3个参数:  {"id",">",1}
		field, fieldOK := argsReal[0].(string)
		op, opOK := argsReal[1].(string)
		if !fieldOK || !opOK || !inArray(op, b.GetOperator()) {
			err = errors.New("where parameter is wrong")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}

		paramsToArr = append(paramsToArr, b.AddFieldQuotesOracle(field))
		paramsToArr = append(paramsToArr, op)

		switch strings.Trim(strings.ToLower(op), " ") {
		case "is null", "is not null":
			if argsReal[2] != nil {
				err = errors.New("where parameter is wrong")
				b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
				return
			}
		case "like", "not like":
			paramsToArr = append(paramsToArr, b.GetPlaceholder())
			b.IOrm.SetBindValues(argsReal[2])
		case "in", "not in":
			var ar2 = New(argsReal[2]).Slice()
			tmp := make([]string, 0, len(ar2))
			for _, item := range ar2 {
				tmp = append(tmp, b.GetPlaceholder())
				b.IOrm.SetBindValues(New(item).Interface())
			}
			paramsToArr = append(paramsToArr, "("+strings.Join(tmp, ",")+")")
		case "between", "not between":
			var ar2 = New(argsReal[2]).Slice()
			if len(ar2) < 2 {
				err = errors.New("between requires two parameters")
				b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
				return
			}
			paramsToArr = append(paramsToArr, b.GetPlaceholder()+" and "+b.GetPlaceholder())
			b.IOrm.SetBindValues(ar2[0].Interface())
			b.IOrm.SetBindValues(ar2[1].Interface())
		default:
			paramsToArr = append(paramsToArr, b.GetPlaceholder())
			b.IOrm.SetBindValues(argsReal[2])
		}
	case 2:
		field, ok := argsReal[0].(string)
		if !ok {
			return "", errors.New("where field must be string")
		}
		paramsToArr = append(paramsToArr, b.AddFieldQuotesOracle(field))
		paramsToArr = append(paramsToArr, "=")
		paramsToArr = append(paramsToArr, b.GetPlaceholder())
		b.IOrm.SetBindValues(argsReal[1])
	default:
		return "", errors.New("where parameter is wrong")
	}

	return strings.Join(paramsToArr, " "), nil
}

// GetOperator ...
func (b *BuilderOracle) GetOperator() []string {
	return b.BuilderDefault.GetOperator()
}

// 实现接口
// BuildQuery : build query sql string
func (b *BuilderOracle) BuildQuery(o IOrm) (sqlStr string, args []interface{}, err error) {
	return NewBuilderOracle(o).SetDriver(DriverOracle).BuildQueryOra()
}

// BuildExecut : build execute sql string
func (b *BuilderOracle) BuildExecute(o IOrm, operType string) (sqlStr string, args []interface{}, err error) {
	return NewBuilderOracle(o).SetDriver(DriverOracle).BuildExecuteOra(operType)
}
