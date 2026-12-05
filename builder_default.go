package gorose

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

var operator = []string{"=", ">", "<", "!=", "<>", ">=", "<=", "like", "not like",
	"in", "not in", "between", "not between", "regexp", "not regexp", "is null", "is not null"}

// BuilderDefault 默认构造器, 其他的可以继承这个, 重写方法即可
type BuilderDefault struct {
	IOrm
	operator    []string
	placeholder int
	driver      string
	bindValues  []interface{}
	current     IBuilder
	subQuery    bool
}

// NewBuilderDefault 初始化
func NewBuilderDefault(o IOrm, current IBuilder) *BuilderDefault {
	//onceBuilderDefault.Do(func() {
	//	builderDefault = new(BuilderDefault)
	//	builderDefault.operator = operator
	//	builderDefault.driver = "mysql"
	//})

	builderDefault := new(BuilderDefault)
	builderDefault.operator = operator
	builderDefault.driver = "mysql"

	builderDefault.IOrm = o
	// 每次使用的时候, 重置为0, 方便pg的占位符使用
	builderDefault.placeholder = 0

	builderDefault.current = current
	return builderDefault
}

// SetDriver 设置驱动, 方便获取占位符使用
func (b *BuilderDefault) SetDriver(dr string) *BuilderDefault {
	b.driver = dr
	return b
}

// SetBindValues ...
func (b *BuilderDefault) SetBindValues(bv interface{}) {
	b.bindValues = append(b.bindValues, bv)
}

// GetBindValues ...
func (b *BuilderDefault) GetBindValues() []interface{} {
	return b.bindValues
}

// GetPlaceholder 获取占位符
func (b *BuilderDefault) GetPlaceholder() (phstr string) {
	switch b.driver {
	case "postgres":
		// builder 为单次构建的临时对象, 无并发访问, 无需加锁
		b.placeholder++
		phstr = "$" + strconv.Itoa(b.placeholder)
	default:
		phstr = "?"
	}
	return
}

// BuildQuery 构造query
func (b *BuilderDefault) BuildQuery() (sqlStr string, args []interface{}, err error) {
	//b.IOrm = o
	//subquery
	if b.IOrm.IsSubQuery() {
		b.bindValues = b.IOrm.GetBindValues()
	}
	//fmt.Println("kggsvv", b.IOrm.GetBindValues())
	//fmt.Println("kggs1", args)
	join, err := b.BuildJoin()
	if err != nil {
		b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
		return
	}
	//fmt.Println("kggs2", args)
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
	//fmt.Println("kggs3", args)
	// 原始片段先做注入边界校验, 校验失败直接返回错误
	if err = validateSQLFragments(
		"fields", strings.Join(b.IOrm.GetFields(), ","),
		"group", b.IOrm.GetGroup(),
		"having", b.IOrm.GetHaving(),
		"order", b.IOrm.GetOrder(),
	); err != nil {
		b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
		return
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
	// 直接字符串拼接, 避免热路径上 fmt.Sprintf 的反射开销
	sqlStr = "SELECT " + b.BuildDistinct() + b.BuildFields() + " FROM " + b.BuildTable() + join + where +
		b.BuildGroup() + b.BuildHaving() + orderStr + b.BuildLimit() + b.BuildOffset()

	//args = b.bindParams
	args = b.GetBindValues()
	//fmt.Println("kggs4", args)
	return
}

// BuilderDefault.BuildExecut : build execute query string
func (b *BuilderDefault) BuildExecute(operType string) (sqlStr string, args []interface{}, err error) {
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
		if update == "" && insertkey == "" {
			err = errors.New("传入数据为空")
			return
		}
	}

	var where string
	switch operType {
	case "insert":
		sqlStr = "INSERT INTO " + b.BuildTable() + " (" + insertkey + ") VALUES " + insertval
	case "replace":
		sqlStr = "REPLACE INTO " + b.BuildTable() + " (" + insertkey + ") VALUES " + insertval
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
	}

	args = b.GetBindValues()
	return
}

// BuildData : build inert or update data
func (b *BuilderDefault) BuildData(operType string) (string, string, string) {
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
	case reflect.String:
		return ref.String(), "", ""
	}
	return "", "", ""
}

// BuildData2 ...
func (b *BuilderDefault) BuildData2(operType string) (string, string, string) {
	// insert
	var dataFields []string
	var dataValues []string
	// update or delete
	var dataObj []string

	data := b.IOrm.GetData()

	switch data := data.(type) {
	case string:
		dataObj = append(dataObj, data)
	case []map[string]interface{}, []Data: // insert multi datas ([]map[string]interface{})
		sliceData := New(data).Slice()
		if len(sliceData) == 0 {
			return "", "", ""
		}
		// map 遍历的 key 天然唯一, 直接收集即可
		for key := range sliceData[0].MapStringT() {
			dataFields = append(dataFields, b.current.AddFieldQuotes(key))
		}
		for _, itemt := range sliceData {
			item := itemt.MapStringT()
			var dataValuesSub []string
			for _, key := range dataFields {
				if item[key] == nil {
					dataValuesSub = append(dataValuesSub, "null")
				} else {
					dataValuesSub = append(dataValuesSub, b.GetPlaceholder())
					b.SetBindValues(item[key])
				}
			}
			dataValues = append(dataValues, "("+strings.Join(dataValuesSub, ",")+")")
		}
	case map[string]interface{}, Data: // update or insert (map[string]interface{})
		var dataValuesSub []string
		for key, val := range New(data).MapStringT() {
			if operType == "insert" {
				// insert
				dataFields = append(dataFields, b.current.AddFieldQuotes(key))
				if val.Interface() == nil {
					dataValuesSub = append(dataValuesSub, "null")
				} else {
					dataValuesSub = append(dataValuesSub, b.GetPlaceholder())
					b.SetBindValues(val.Interface())
				}
			} else if operType == "update" {
				// update
				quotedKey := b.current.AddFieldQuotes(key)
				if val.Interface() == nil {
					dataObj = append(dataObj, quotedKey+"=null")
				} else {
					dataObj = append(dataObj, quotedKey+"="+b.GetPlaceholder())
					b.SetBindValues(val.Interface())
				}
			}
		}
		if operType == "insert" {
			// insert
			dataValues = append(dataValues, "("+strings.Join(dataValuesSub, ",")+")")
		}
	default:
		//ref := reflect.Indirect(reflect.ValueOf(data))
		//switch ref.Kind() {
		//case reflect.Struct:
		//	structEngin.New().StructContent2Map(data)
		//case reflect.Map:
		//case reflect.Slice:
		//	switch ref.Type().Elem().Kind() {
		//	case reflect.Struct:
		//	case reflect.Map:
		//	}
		//}

		return "", "", ""
	}

	return strings.Join(dataObj, ","), strings.Join(dataFields, ","), strings.Join(dataValues, ",")
}

func (b *BuilderDefault) parseData(operType string, data []map[string]interface{}) (string, string, string) {
	// insert
	var insertFields []string
	var insertValues []string
	// update or delete
	var dataObj []string

	if len(data) == 0 {
		return "", "", ""
	}
	// 构造过程会补入向量字段并改写序列化值, 必须复制 map,
	// 否则调用方持有的原始 Data 会被污染, 同一对象二次 Insert 带上多余字段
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

	// map 遍历的 key 天然唯一, 直接收集即可, 避免反射版 inArray 的 O(n^2) 去重
	for key := range data[0] {
		insertFields = append(insertFields, key)
	}
	for _, item := range data {
		// 定义插入1条数据的存储
		var insertValuesSub []string
		for _, key := range insertFields {
			if increment, ok := item[key].(incrementExpression); ok {
				quotedKey := b.current.AddFieldQuotes(key)
				dataObj = append(dataObj, quotedKey+" = "+quotedKey+" "+increment.operator+" "+b.GetPlaceholder())
				b.SetBindValues(increment.value)
				continue
			}
			placeholder := b.GetPlaceholder()
			expr := placeholder
			if item[key] == nil {
				if operType == "insert" || operType == "replace" {
					// 放入占位符
					insertValuesSub = append(insertValuesSub, placeholder)
				}
				// 保存真正的 SQL NULL, 不能写入字面量字符串 "null"
				b.SetBindValues(nil)
			} else {
				// 向量类型: 按驱动序列化(如 mysql 需要 STRING_TO_VECTOR 包裹)
				if vi, ok := item[key].(VectorValue); ok {
					expr, item[key] = b.vectorValueExpr(placeholder, vi)
				}
				if operType == "insert" || operType == "replace" {
					// 放入占位符
					insertValuesSub = append(insertValuesSub, expr)
				}
				// 保存真正的值
				b.SetBindValues(item[key])
			}
			// update
			dataObj = append(dataObj, b.current.AddFieldQuotes(key)+" = "+expr)
		}
		insertValues = append(insertValues, "("+strings.Join(insertValuesSub, ",")+")")
	}
	var tmpInsertFields = insertFields[:0]
	for _, v := range insertFields {
		tmpInsertFields = append(tmpInsertFields, b.current.AddFieldQuotes(v))
	}
	return strings.Join(dataObj, ","), strings.Join(tmpInsertFields, ","), strings.Join(insertValues, ",")
}

// BuildJoin ...
func (b *BuilderDefault) BuildJoin() (s string, err error) {
	// 用户传入的join参数+join类型
	var join []interface{}
	var returnJoinArr []string
	joinArr := b.GetJoin()

	for _, join = range joinArr {
		var w string
		var ok bool
		// 用户传入 join 的where值, 即第二个参数
		var args []interface{}

		if len(join) != 2 {
			err = errors.New("join conditions are wrong")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}

		// 获取真正的用户传入的join参数
		if args, ok = join[1].([]interface{}); !ok {
			err = errors.New("join conditions are wrong")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}

		argsLength := len(args)
		var prefix = b.IOrm.GetISession().GetIEngin().GetPrefix()
		// 如果表名是 struct,则需要解析出表名
		if argsLength > 1 {
			// 只有长度大于2,才有可能使用对象.不然,就是个字符串
			switch args[0].(type) {
			case string:
				break
			default:
				if args[0] == nil {
					return "", errors.New("join table is nil")
				}
				rl := reflect.ValueOf(args[0])
				if rl.Kind() == reflect.Ptr && rl.IsNil() {
					return "", errors.New("join table is nil")
				}
				if tn := rl.MethodByName("TableName"); tn.IsValid() {
					mt := tn.Type()
					if mt.NumIn() == 0 && mt.NumOut() == 1 && mt.Out(0).Kind() == reflect.String {
						args[0] = tn.Call(nil)[0].String()
					}
				}
			}
		}
		switch argsLength {
		case 1: // join字符串 raw
			w = fmt.Sprintf("%s%s", prefix, args[0])
		case 2: // join表 + 字符串
			table, tableOK := args[0].(string)
			condition, conditionOK := args[1].(string)
			if !tableOK || !conditionOK {
				return "", errors.New("join format error")
			}
			w = quoteTableReference(prefix+table, b.current.AddFieldQuotes, false) + " ON " + condition
		case 3: // join表 + (a字段=b字段)
			table, tableOK := args[0].(string)
			left, leftOK := args[1].(string)
			right, rightOK := args[2].(string)
			if !tableOK || !leftOK || !rightOK {
				return "", errors.New("join format error")
			}
			w = quoteTableReference(prefix+table, b.current.AddFieldQuotes, false) + " ON " +
				b.current.AddFieldQuotes(left) + " = " + b.current.AddFieldQuotes(right)
		case 4: // join表 + (a字段+关系+b字段)
			table, tableOK := args[0].(string)
			left, leftOK := args[1].(string)
			op, opOK := args[2].(string)
			right, rightOK := args[3].(string)
			if !tableOK || !leftOK || !opOK || !rightOK || !inArray(op, b.GetOperator()) {
				return "", errors.New("join format error")
			}
			w = quoteTableReference(prefix+table, b.current.AddFieldQuotes, false) + " ON " +
				b.current.AddFieldQuotes(left) + " " + op + " " + b.current.AddFieldQuotes(right)
		default:
			err = errors.New("join format error")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}

		returnJoinArr = append(returnJoinArr, " "+join[0].(string)+" JOIN "+w)
	}

	return strings.Join(returnJoinArr, " "), nil
}

// BuildWhere ...
func (b *BuilderDefault) BuildWhere() (where string, err error) {
	var beforeParseWhere = b.IOrm.GetWhere()
	where, err = b.parseWhere(b.IOrm)
	b.IOrm.SetWhere(beforeParseWhere)
	return If(where == "", "", " WHERE "+where).(string), err
}

// BuildDistinct ...
func (b *BuilderDefault) BuildDistinct() (dis string) {
	return If(b.IOrm.GetDistinct(), "DISTINCT ", "").(string)
}

// BuildFields ...
func (b *BuilderDefault) BuildFields() string {
	fields := b.IOrm.GetFields()
	if len(fields) == 0 {
		return "*"
	}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		for _, item := range splitTopLevel(field, ',') {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if isPlainIdentifier(item) {
				item = b.current.AddFieldQuotes(item)
			}
			parts = append(parts, item)
		}
	}
	if len(parts) == 0 {
		return "*"
	}
	return strings.Join(parts, ",")
}

// BuildTable ...
func (b *BuilderDefault) BuildTable() string {
	return quoteTableReference(b.IOrm.GetTable(), b.current.AddFieldQuotes, b.IOrm.IsSubQuery())
}

// BuildGroup ...
func (b *BuilderDefault) BuildGroup() string {
	group := b.IOrm.GetGroup()
	if group == "" {
		return ""
	}
	items := splitTopLevel(group, ',')
	for i, item := range items {
		item = strings.TrimSpace(item)
		if isPlainIdentifier(item) {
			item = b.current.AddFieldQuotes(item)
		}
		items[i] = item
	}
	return " GROUP BY " + strings.Join(items, ",")
}

// BuildHaving ...
func (b *BuilderDefault) BuildHaving() string {
	return If(b.IOrm.GetHaving() == "", "", " HAVING "+b.IOrm.GetHaving()).(string)
}

// BuildOrder ...
func (b *BuilderDefault) BuildOrder() string {
	order := b.IOrm.GetOrder()
	if order == "" {
		return ""
	}
	items := splitTopLevel(order, ',')
	for i, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		tokens := strings.Fields(item)
		if len(tokens) > 1 {
			direction := strings.ToLower(tokens[len(tokens)-1])
			if direction != "asc" && direction != "desc" || len(tokens) > 2 {
				// 方向不在白名单或字段含空格: 整体作为标识符引用, 阻断注入
				items[i] = b.current.AddFieldQuotes(item)
				continue
			}
			field := strings.Join(tokens[:len(tokens)-1], " ")
			if isPlainIdentifier(field) {
				field = b.current.AddFieldQuotes(field)
			} else if err := validateSQLFragment("order field", field); err != nil {
				items[i] = b.current.AddFieldQuotes(item)
				continue
			}
			items[i] = field + " " + strings.ToUpper(direction)
			continue
		}
		if isPlainIdentifier(item) {
			items[i] = b.current.AddFieldQuotes(item)
		} else if err := validateSQLFragment("order", item); err != nil {
			items[i] = b.current.AddFieldQuotes(item)
		}
	}
	return " ORDER BY " + strings.Join(items, ",")
}

// BuildLimit ...
func (b *BuilderDefault) BuildLimit() string {
	//if b.IOrm.GetUnion() != nil {
	//	return ""
	//}
	// 负数或 0 均不输出 LIMIT: LIMIT -1 在部分驱动下会被当作"无限制"
	limit := b.IOrm.GetLimit()
	if limit <= 0 {
		return ""
	}
	return " LIMIT " + strconv.Itoa(limit)
}

// BuildOffset ...
func (b *BuilderDefault) BuildOffset() string {
	//if b.BuildLimit() == "" {
	//	return ""
	//}
	if b.IOrm.GetUnion() != nil {
		return ""
	}
	// 负数 OFFSET 无意义, 且可能是 Page 计算溢出后的结果, 直接丢弃
	offset := b.IOrm.GetOffset()
	if offset <= 0 {
		return ""
	}
	return " OFFSET " + strconv.Itoa(offset)
}

// parseWhere : parse where condition
func (b *BuilderDefault) parseWhere(ormApi IOrm) (string, error) {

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
		case 4: //SubWhere专用4+1参数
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
			case map[string]interface{}: // map
				var whereArr []string
				for key, val := range paramReal {
					whereArr = append(whereArr, b.current.AddFieldQuotes(key)+"="+b.GetPlaceholder())
					b.SetBindValues(val)
				}
				if len(whereArr) != 0 {
					where = append(where, condition+" ("+strings.Join(whereArr, " and ")+")")
				}
			case Data: // map
				var whereArr []string
				for key, val := range paramReal {
					whereArr = append(whereArr, b.current.AddFieldQuotes(key)+"="+b.GetPlaceholder())
					b.SetBindValues(val)
				}
				if len(whereArr) != 0 {
					where = append(where, condition+" ("+strings.Join(whereArr, " and ")+")")
				}
			case []interface{}: // 一维数组
				if len(paramReal) == 0 {
					return "", errors.New("where data is empty")
				}
				switch params[0].([]interface{})[0].(type) {
				case map[string]interface{}:
					var whereArrs [][]string
					for _, iparamReal2 := range paramReal {
						whereMap, ok := iparamReal2.(map[string]interface{})
						if !ok {
							return "", errors.New("where data format is wrong")
						}
						var whereArr []string
						for key, val := range whereMap {
							whereArr = append(whereArr, b.current.AddFieldQuotes(key)+"="+b.GetPlaceholder())
							b.SetBindValues(val)
						}
						whereArrs = append(whereArrs, whereArr)
					}
					if len(whereArrs) != 0 {
						var whereArr []string
						for _, arr := range whereArrs {
							whereArr = append(whereArr, " ("+strings.Join(arr, " "+"and"+" ")+")")
						}
						switch condition {
						case "andor":
							where = append(where, "and ("+strings.Join(whereArr, " or ")+")")

						case "orand":
							where = append(where, "or ("+strings.Join(whereArr, " and ")+")")

						default:
							where = append(where, condition+" ("+strings.Join(whereArr, " "+condition+" ")+")")
						}
					}

				default:
					var whereArr []string
					whereMoreLength := len(paramReal)
					switch whereMoreLength {
					case 3, 2, 1:
						res, err := b.parseParams(paramReal, ormApi)
						if err != nil {
							return res, err
						}
						whereArr = append(whereArr, res)
					default:
						return "", errors.New("where data format is wrong1")
					}
					if len(whereArr) != 0 {
						where = append(where, condition+" ("+strings.Join(whereArr, " and ")+")")
					}
				}

			case [][]interface{}: // 二维数组
				var whereMore []string
				for _, arr := range paramReal { // {{"a", 1}, {"id", ">", 1}}
					whereMoreLength := len(arr)
					switch whereMoreLength {
					case 3, 2, 1:
						res, err := b.parseParams(arr, ormApi)
						if err != nil {
							return res, err
						}
						whereMore = append(whereMore, res)
					default:
						return "", errors.New("where data format is wrong2")
					}
				}
				if len(whereMore) != 0 {
					where = append(where, condition+" ("+strings.Join(whereMore, " and ")+")")
				}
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
				return "", errors.New("where data format is wrong3")
			}
		case 0:
			// 空参数列表(如条件调用的 OrWhere())视为无条件, 保持 no-op
			continue
		default:
			// 参数个数不在支持范围内(≥5)时必须报错, 否则条件会被静默丢弃,
			// 生成不带 WHERE 的语句造成越权读取
			return "", errors.New("where data format is wrong: unsupported parameter count")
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

/**
 * 将where条件中的参数转换为where条件字符串
 * example: {"id",">",1}, {"age", 18}
 */
// parseParams : 将where条件中的参数转换为where条件字符串
func (b *BuilderDefault) parseParams(args []interface{}, _ IOrm) (s string, err error) {
	paramsLength := len(args)
	argsReal := args

	// 存储当前所有数据的数组
	var paramsToArr []string

	switch paramsLength {
	case 4: //SubWhere专用4+1参数
		field, ok := argsReal[0].(string)
		conditionSQL, conditionOK := argsReal[2].(string)
		if !ok || !conditionOK || !inArray(argsReal[1], b.GetOperator()) {
			err = errors.New("where parameter is wrong")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}
		// SubWhere 的条件片段无法参数化, 必须做注入边界校验,
		// 否则 "1=1) OR (1=1" 可闭合外层括号后逃逸
		if err = validateSQLFragment("sub where", conditionSQL); err != nil {
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}

		paramsToArr = append(paramsToArr, b.current.AddFieldQuotes(field))
		paramsToArr = append(paramsToArr, argsReal[1].(string))

		paramsToArr = append(paramsToArr, "("+conditionSQL+")")

		var ar2 = New(argsReal[3]).Slice()
		for _, item := range ar2 {
			b.SetBindValues(New(item).Interface())
		}

	case 3: // 常规3个参数:  {"id",">",1}
		field, ok := argsReal[0].(string)
		if !ok || !inArray(argsReal[1], b.GetOperator()) {
			err = errors.New("where parameter is wrong")
			b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
			return
		}

		paramsToArr = append(paramsToArr, b.current.AddFieldQuotes(field))
		paramsToArr = append(paramsToArr, argsReal[1].(string))

		switch strings.Trim(strings.ToLower(New(argsReal[1]).String()), " ") {
		case "is null", "is not null":
			if argsReal[2] != nil {
				err = errors.New("where parameter is wrong")
				b.IOrm.GetISession().GetIEngin().GetLogger().Error(err.Error())
				return
			}
		//case "like", "not like":
		//	paramsToArr = append(paramsToArr, b.GetPlaceholder())
		//	b.SetBindValues(argsReal[2])
		case "in", "not in":
			var ar2 = New(argsReal[2]).Slice()
			tmp := make([]string, 0, len(ar2))
			for _, item := range ar2 {
				tmp = append(tmp, b.GetPlaceholder())
				b.SetBindValues(New(item).Interface())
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
			b.SetBindValues(ar2[0].Interface())
			b.SetBindValues(ar2[1].Interface())

		default:
			paramsToArr = append(paramsToArr, b.GetPlaceholder())
			b.SetBindValues(argsReal[2])
		}
	case 2:
		field, ok := argsReal[0].(string)
		if !ok {
			return "", errors.New("where field must be string")
		}
		paramsToArr = append(paramsToArr, b.current.AddFieldQuotes(field))
		paramsToArr = append(paramsToArr, "=")
		paramsToArr = append(paramsToArr, b.GetPlaceholder())
		b.SetBindValues(argsReal[1])
	case 1:
		condition, ok := argsReal[0].(string)
		if !ok {
			return "", errors.New("raw where condition must be string")
		}
		paramsToArr = append(paramsToArr, condition)
	}

	return strings.Join(paramsToArr, " "), nil
}

// GetOperator ...
func (b *BuilderDefault) GetOperator() []string {
	return b.operator
}

// IPlaceholder 占位符生成接口: 方言 builder(如 oracle 的 :N)可各自实现
type IPlaceholder interface {
	GetPlaceholder() string
}

// vectorPlaceholder 向量表达式占位符: 优先使用 current 的方言实现
func (b *BuilderDefault) vectorPlaceholder() string {
	if p, ok := b.current.(IPlaceholder); ok {
		return p.GetPlaceholder()
	}
	return b.GetPlaceholder()
}

// vectorBind 向量相关的绑定参数: oracle 的构建走 IOrm(orm.bindValues), 其他走 builder 本地
func (b *BuilderDefault) vectorBind(v interface{}) {
	if b.driver == DriverOracle {
		b.IOrm.SetBindValues(v)
		return
	}
	b.SetBindValues(v)
}

// quoteVectorField 向量字段加引号: oracle 使用双引号, 其他按 current(builder) 的规则
func (b *BuilderDefault) quoteVectorField(field string) string {
	if b.driver == DriverOracle {
		return FieldQuotesDefault{}.AddFieldQuotesOracle(field)
	}
	if b.current != nil {
		return b.current.AddFieldQuotes(field)
	}
	return field
}

// vectorValueExpr 生成向量字段的 SQL 表达式与绑定值:
// mysql 的 VECTOR 是二进制类型, 需要 STRING_TO_VECTOR 包裹;
// clickhouse 直接绑定 []float32; postgres/mssql/oracle/sqlite 绑定文本形式
func (b *BuilderDefault) vectorValueExpr(placeholder string, v VectorValue) (expr string, bind interface{}) {
	switch vv := v.(type) {
	case Vector:
		switch b.driver {
		case DriverMysql:
			return "STRING_TO_VECTOR(" + placeholder + ")", vv.String()
		case DriverClickhouse:
			return placeholder, []float32(vv)
		default:
			return placeholder, vv.String()
		}
	case VectorString:
		if b.driver == DriverMysql {
			return "STRING_TO_VECTOR(" + placeholder + ")", string(vv)
		}
		return placeholder, string(vv)
	}
	return placeholder, v
}

// buildVectorDistance 生成向量距离表达式, 并绑定查询向量参数。
// 统一"距离"语义: 值越小越相似, 配合升序排序(默认 ORDER BY)使用。
func (b *BuilderDefault) buildVectorDistance(field string, value VectorValue, metric VectorMetric) (string, error) {
	if !metric.valid() {
		return "", errors.New("向量度量不支持: " + string(metric))
	}
	switch vv := value.(type) {
	case Vector:
		if len(vv) == 0 {
			return "", errors.New("向量值不能为空")
		}
	case VectorString:
		if string(vv) == "" {
			return "", errors.New("向量值不能为空")
		}
	default:
		return "", errors.New("向量值类型不支持")
	}

	b.vectorBind(vectorToBind(value, b.driver))
	ph := b.vectorPlaceholder()
	fieldQ := b.quoteVectorField(field)

	switch b.driver {
	case DriverPostgres:
		switch metric {
		case VectorL2:
			return fieldQ + " <-> " + ph, nil
		case VectorCosine:
			return fieldQ + " <=> " + ph, nil
		case VectorDot:
			// <#> 为负内积, 升序即相似度降序
			return fieldQ + " <#> " + ph, nil
		}
	case DriverMysql:
		return "DISTANCE(" + fieldQ + ", " + ph + ", '" + metric.canonicalName() + "')", nil
	case DriverMsSql:
		return "VECTOR_DISTANCE('" + strings.ToLower(metric.canonicalName()) + "', " + fieldQ + ", " + ph + ")", nil
	case DriverOracle:
		return "VECTOR_DISTANCE('" + metric.canonicalName() + "', " + fieldQ + ", " + ph + ")", nil
	case DriverClickhouse:
		switch metric {
		case VectorL2:
			return "L2Distance(" + fieldQ + ", " + ph + ")", nil
		case VectorCosine:
			return "cosineDistance(" + fieldQ + ", " + ph + ")", nil
		case VectorDot:
			// 取负内积, 保持"值越小越相似"的距离语义
			return "-dotProduct(" + fieldQ + ", " + ph + ")", nil
		}
	}
	return "", errors.New("当前驱动 [" + b.driver + "] 不支持向量检索")
}

// buildVectorWheres 构建向量距离过滤条件(WhereVectorDistance)
func (b *BuilderDefault) buildVectorWheres() (string, error) {
	items := b.IOrm.GetVectorWheres()
	if len(items) == 0 {
		return "", nil
	}
	var parts []string
	for _, it := range items {
		switch it.Op {
		case VectorOpEq, VectorOpLt, VectorOpLte, VectorOpGt, VectorOpGte:
		default:
			return "", errors.New("向量距离比较操作符不支持: " + string(it.Op))
		}
		expr, err := b.buildVectorDistance(it.Field, it.Value, it.Metric)
		if err != nil {
			return "", err
		}
		parts = append(parts, expr+" "+string(it.Op)+" "+b.GetPlaceholder())
		b.vectorBind(it.Threshold)
	}
	return strings.Join(parts, " AND "), nil
}

// buildVectorOrders 构建向量距离排序(OrderVector)
func (b *BuilderDefault) buildVectorOrders() (string, error) {
	items := b.IOrm.GetVectorOrders()
	if len(items) == 0 {
		return "", nil
	}
	var parts []string
	for _, it := range items {
		expr, err := b.buildVectorDistance(it.Field, it.Value, it.Metric)
		if err != nil {
			return "", err
		}
		parts = append(parts, expr)
	}
	return strings.Join(parts, ", "), nil
}
