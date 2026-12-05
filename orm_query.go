package gorose

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
)

// Select : select one or more rows , relation limit set
func (dba *Orm) Select() error {
	switch dba.GetIBinder().GetBindType() {
	case OBJECT_STRUCT, OBJECT_MAP, OBJECT_MAP_T:
		dba.Limit(1)
	}
	// 构建sql
	sqlStr, args, err := dba.BuildSql()
	if err != nil {
		return err
	}
	// 执行查询
	_, err = dba.GetISession().Query(sqlStr, args...)
	return err
}

func (dba *Orm) Scan(scan_to_struct interface{}) error {
	dstVal := reflect.ValueOf(scan_to_struct)
	sliceVal := reflect.Indirect(dstVal)
	switch sliceVal.Kind() {
	case reflect.Struct: // struct
		dba.Limit(1)
		sqlStr, args, err := dba.BuildSql()
		if err != nil {
			return err
		}
		dba.GetIBinder().SetBindType(OBJECT_STRUCT)
		dba.GetIBinder().SetBindResult(scan_to_struct)
		if len(dba.GetIBinder().GetBindFields()) == 0 {
			dba.GetIBinder().SetBindFields(getTagName(dba.GetIBinder().GetBindResult(), getTagname()))
		}
		switch dstVal.Kind() {
		case reflect.Ptr, reflect.Struct:
			break
		default:
			return errors.New("传入的对象有误,示例:var user User,传入 &user{}")
		}
		_, err = dba.GetISession().Query(sqlStr, args...)
		return err

	case reflect.Slice:
		eltType := sliceVal.Type().Elem()
		switch eltType.Kind() {
		case reflect.Struct:
			sqlStr, args, err := dba.BuildSql()
			if err != nil {
				return err
			}
			dba.GetIBinder().SetBindType(OBJECT_STRUCT_SLICE)
			br := reflect.New(eltType)
			dba.GetIBinder().SetBindResult(br.Interface())
			dba.GetIBinder().SetBindResultSlice(sliceVal)
			if len(dba.GetIBinder().GetBindFields()) == 0 {
				dba.GetIBinder().SetBindFields(getTagName(dba.GetIBinder().GetBindResult(), getTagname()))
			}
			switch dstVal.Kind() {
			case reflect.Ptr, reflect.Struct:
				break
			default:
				return errors.New("传入的对象有误,示例:var user User,传入 &user{}")
			}
			_, err = dba.GetISession().Query(sqlStr, args...)
			return err

		default:
			return errors.New("传入[]struct{}将会解析成多条，类似Get方法，注意需要传入指针值，例如传入：&User{},而不是：User{}，不要用这个方法传入Map")

		}

	default:
		return errors.New("传入struct{}可以解析单条，类似Find方法，传入[]struct{}将会解析成多条，类似Get方法，注意需要传入指针值，例如传入：&User{},而不是：User{}，不要用这个方法传入Map")
	}
}

// First : select one row , relation limit set
func (dba *Orm) First() (result Data, err error) {
	dba.GetIBinder().SetBindType(OBJECT_STRING)
	err = dba.Limit(1).Select()
	if err != nil {
		return
	}
	res := dba.GetISession().GetBindAll()
	if len(res) > 0 {
		result = res[0]
	}
	return
}

func (dba *Orm) Find() (result Data, err error) {
	return dba.First()
}

// Get : select more rows , relation limit set
func (dba *Orm) Get() (result []Data, err error) {
	dba.GetIBinder().SetBindType(OBJECT_STRING)
	tabname := dba.GetISession().GetIBinder().GetBindName()
	prefix := dba.GetISession().GetIBinder().GetBindPrefix()
	tabname2 := strings.TrimPrefix(tabname, prefix)
	dba.ResetTable()
	dba.Table(tabname2)
	err = dba.Select()
	result = dba.GetISession().GetBindAll()
	return
}

func (dba *Orm) quoteField(field string) string {
	return NewBuilder(dba.GetISession().GetIEngin().GetDriver()).AddFieldQuotes(field)
}

func (dba *Orm) quoteAggregateField(field string) string {
	field = strings.TrimSpace(field)
	if fields := strings.Fields(field); len(fields) > 1 && strings.EqualFold(fields[0], "DISTINCT") {
		return "DISTINCT " + dba.quoteField(strings.TrimSpace(field[len(fields[0]):]))
	}
	return dba.quoteField(field)
}

// Count : select count rows
func (dba *Orm) Count(args ...string) (int64, error) {
	fields := "*"
	if len(args) > 0 {
		fields = dba.quoteAggregateField(args[0])
	}
	count, err := dba._unionBuild("COUNT", fields)
	if count == nil {
		return 0, err
	}
	return New(count).Int64(), err
}

// Counts is a Nested-Count function in order to solve the wrong number output when using count and groupBy in the same time : select count (select count.....)
func (dba *Orm) Counts(count_fileds ...string) (int64, error) {
	if dba.group == "" {
		return dba.Count(count_fileds...)
	} else {
		//temporary remove order in case of the renamed order not found which cause error sql
		order := dba.order
		dba.order = ""
		dba.limit = 0
		if len(dba.fields) < 1 {
			dba.fields = []string{"1"}
		}
		//fmt.Println(dba.fields)
		//dba.fields = []string{"count(DISTINCT " + dba.group + ") as count"}
		// 构建sql
		sqls, args, err := dba.BuildSql()
		//fmt.Println(sqls)
		if err != nil {
			return 0, err
		}
		dba.order = order
		total_number, err := dba.Query(`SELECT COUNT(*) as COUNT from(`+sqls+`) as COUNTS`, args...)
		if err != nil {
			return 0, err
		}
		//fmt.Println(dba.LastSql())
		if len(total_number) < 1 {
			return 0, err
		}
		return New(total_number[0]["COUNT"]).Int64(), err
	}
}

// Sum : select sum field
func (dba *Orm) Sum(sum string) (interface{}, error) {
	return dba._unionBuild("sum", sum)
}

// Avg : select avg field
func (dba *Orm) Avg(avg string) (interface{}, error) {
	return dba._unionBuild("avg", avg)
}

// Max : select max field
func (dba *Orm) Max(max string) (interface{}, error) {
	return dba._unionBuild("max", max)
}

// Min : select min field
func (dba *Orm) Min(min string) (interface{}, error) {
	return dba._unionBuild("min", min)
}

// _unionBuild : build union select real
func (dba *Orm) _unionBuild(union, field string) (interface{}, error) {
	fields := union + "(" + dba.quoteAggregateField(field) + ") as " + union
	dba.fields = []string{fields}

	res, err := dba.First()
	if r, ok := res[union]; ok {
		return r, err
	}
	return 0, err
}

//func (dba *Orm) _unionBuild_bak(union, field string) (interface{}, error) {
//	var tmp interface{}
//
//	dba.union = union + "(" + field + ") as " + union
//	// 缓存fields字段,暂时由union占用
//	fieldsTmp := dba.fields
//	dba.fields = []string{dba.union}
//	dba.GetISession().SetUnion(true)
//
//	// 构建sql
//	sqls, args, err := dba.BuildSql()
//	if err != nil {
//		return tmp, err
//	}
//
//	// 执行查询
//	_, err = dba.GetISession().Query(sqls, args...)
//	if err != nil {
//		return tmp, err
//	}
//
//	// 重置union, 防止复用的时候感染
//	dba.union = ""
//	// 返还fields
//	dba.fields = fieldsTmp
//
//	// 语法糖获取union值
//	if dba.GetISession().GetUnion() != nil {
//		tmp = dba.GetISession().GetUnion()
//		// 获取之后, 释放掉
//		dba.GetISession().SetUnion(nil)
//	}
//
//	return tmp, nil
//}

// Pluck 获取一列数据, 第二个字段可以指定另一个字段的值作为这一列数据的key
func (dba *Orm) Pluck(field string, fieldKey ...string) (v interface{}, err error) {
	res, err := dba.Get()

	if err != nil {
		return
	}

	// 按已知结果集行数预分配容量, 避免 append 反复扩容
	var resMap = make(map[interface{}]interface{}, len(res))
	var resSlice = make([]interface{}, 0, len(res))

	if len(res) > 0 {
		for _, val := range res {
			if len(fieldKey) > 0 {
				resMap[val[fieldKey[0]]] = val[field]
			} else {
				resSlice = append(resSlice, val[field])
			}
		}
	}
	if len(fieldKey) > 0 {
		v = resMap
	} else {
		v = resSlice
	}
	return
}

// Pluck_bak ...
func (dba *Orm) Pluck_bak(field string, fieldKey ...string) (v interface{}, err error) {
	var binder = dba.GetISession().GetIBinder()
	var resMap = make(map[interface{}]interface{}, 0)
	var resSlice = make([]interface{}, 0)

	err = dba.Select()
	if err != nil {
		return
	}

	switch binder.GetBindType() {
	case OBJECT_MAP, OBJECT_MAP_T, OBJECT_STRUCT: // row
		var key, val interface{}
		if len(fieldKey) > 0 {
			key, err = dba.Value(fieldKey[0])
			if err != nil {
				return
			}
			val, err = dba.Value(field)
			if err != nil {
				return
			}
			resMap[key] = val
		} else {
			v, err = dba.Value(field)
			if err != nil {
				return
			}
		}
	case OBJECT_MAP_SLICE, OBJECT_MAP_SLICE_T:
		for _, item := range New(binder.GetBindResultSlice().Interface()).Slice() {
			val := item.MapInterfaceT()
			if len(fieldKey) > 0 {
				resMap[val[fieldKey[0]].Interface()] = val[field].Interface()
			} else {
				resSlice = append(resSlice, val[field].Interface())
			}
		}
	case OBJECT_STRUCT_SLICE: // rows
		var brs = binder.GetBindResultSlice()
		for i := 0; i < brs.Len(); i++ {
			val := reflect.Indirect(brs.Index(i))
			if len(fieldKey) > 0 {
				mapkey := dba._valueFromStruct(val, fieldKey[0])
				mapVal := dba._valueFromStruct(val, field)
				resMap[mapkey] = mapVal
			} else {
				resSlice = append(resSlice, dba._valueFromStruct(val, field))
			}
		}
	case OBJECT_STRING:
		res := dba.GetISession().GetBindAll()
		if len(res) > 0 {
			for _, val := range res {
				if len(fieldKey) > 0 {
					resMap[val[fieldKey[0]]] = val[field]
				} else {
					resSlice = append(resSlice, val[field])
				}
			}
		}
	}
	if len(fieldKey) > 0 {
		v = resMap
	} else {
		v = resSlice
	}
	return
}

// Type is get a row of a field value
func (dba *Orm) Value(field string) (v interface{}, err error) {
	res, err := dba.First()
	if v, ok := res[field]; ok {
		return v, err
	}
	return
}

// Type is get a row of a field value
func (dba *Orm) Column(field string) (v []interface{}, err error) {
	dba.fields = []string{dba.quoteField(field)}
	res, err := dba.Get()
	if err != nil {
		return
	}
	v = []interface{}{}
	for _, re := range res {
		if vt, ok := re[field]; ok {
			v = append(v, vt)
		}
	}
	return
}

// Value_bak ...
func (dba *Orm) Value_bak(field string) (v interface{}, err error) {
	dba.Limit(1)
	err = dba.Select()
	if err != nil {
		return
	}
	var binder = dba.GetISession().GetIBinder()
	switch binder.GetBindType() {
	case OBJECT_MAP, OBJECT_MAP_SLICE, OBJECT_MAP_SLICE_T, OBJECT_MAP_T:
		v = reflect.ValueOf(binder.GetBindResult()).MapIndex(reflect.ValueOf(field)).Interface()
	case OBJECT_STRUCT, OBJECT_STRUCT_SLICE:
		bindResult := reflect.Indirect(reflect.ValueOf(binder.GetBindResult()))
		v = dba._valueFromStruct(bindResult, field)
	case OBJECT_STRING:
		res := dba.GetISession().GetBindAll()
		if len(res) > 0 {
			v = res[0][field]
		}
	}
	return
}
func (dba *Orm) _valueFromStruct(bindResult reflect.Value, field string) (v interface{}) {
	ostype := bindResult.Type()
	for i := 0; i < ostype.NumField(); i++ {
		tag := ostype.Field(i).Tag.Get(getTagname())
		if tag == field || ostype.Field(i).Name == field {
			return bindResult.FieldByName(ostype.Field(i).Name).Interface()
		}
	}
	return
}

// Chunk : 分块处理数据,当要处理很多数据的时候, 我不需要知道具体是多少数据, 我只需要每次取limit条数据,
// 然后不断的增加offset去取更多数据, 从而达到分块处理更多数据的目的
func (dba *Orm) Chunk(limit int, callback func([]Data) error) (err error) {
	var page = 1
	var tabname = dba.GetISession().GetIBinder().GetBindName()
	prefix := dba.GetISession().GetIBinder().GetBindPrefix()
	tabname2 := strings.TrimPrefix(tabname, prefix)
	where, fields, group := dba.where, dba.fields, dba.group

	// 先执行一条看看是否报错, 同时设置指定的limit, offset
	dba.Table(tabname2).Limit(limit).Page(page)
	if err = dba.Select(); err != nil {
		return
	}
	result := dba.GetBindAll()
	for len(result) > 0 {
		if err = callback(result); err != nil {
			break
		}
		page++
		// 清理绑定数据, 进行下一次操作, 因为绑定数据是每一次执行的时候都会解析并保存的
		// 而第二次以后执行的, 都会再次解析并保存, 数据结构是slice, 故会累积起来
		dba.ClearBindValues()
		dba.where, dba.fields, dba.group = where, fields, group
		dba.Table(tabname2).Limit(limit).Page(page)
		if err = dba.Select(); err != nil {
			break
		}
		result = dba.GetBindAll()
	}
	return
}

// ChunkWG : ChunkWG是保留Chunk的使用方法的基础上，新增多线程读取&多线程执行的方式，注意onetime_exec_thread不宜过多，推荐4，不宜过大因为采用的是盲读的方法，详情请参考github-wiki的介绍部分
// 原理与PaginatorWG方法类似，保留了事务隔离性并且加入了
func (dba *Orm) ChunkWG(onetime_exec_thread int, limit int, callback func([]Data) error) (err error) {
	if onetime_exec_thread <= 0 {
		onetime_exec_thread = 1
	}
	if onetime_exec_thread > 20 {
		onetime_exec_thread = 20
	}
	var page = 1
	tabname := dba.GetISession().GetIBinder().GetBindName()
	prefix := dba.GetISession().GetIBinder().GetBindPrefix()
	tabname2 := strings.TrimPrefix(tabname, prefix)
	where, fields, group := dba.where, dba.fields, dba.group
	dba.Table(tabname2).Limit(limit).Page(page)

	if err = dba.Select(); err != nil {
		return
	}
	result := dba.GetBindAll()
	if len(result) < 1 {
		return
	}
	if err = callback(result); err != nil {
		return
	}
	continue_run := true
	for continue_run {
		// 使用有序 slice 代替 sync.Map, 修复杂乱遍历顺序与相同 SQL 互相覆盖的问题
		type pageSQL struct {
			sql  string
			args []interface{}
		}
		pages := make([]pageSQL, 0, onetime_exec_thread)
		for i := 0; i < onetime_exec_thread; i++ {
			page++
			dba.ClearBindValues()
			dba.Table(tabname2).
				Limit(limit).
				Page(page)
			dba.where, dba.fields, dba.group = where, fields, group
			sqlStr, args, err := dba.BuildSql()
			if err != nil {
				return err
			}
			pages = append(pages, pageSQL{sqlStr, args})
		}
		// 每个协程使用独立的 Orm 实例查询, 避免并发读写同一个 Orm/Session 的数据竞争;
		// 各协程结果写入 results 中自己的下标, 主协程在 wg.Wait() 之后统一读取, 无竞态
		var wg sync.WaitGroup
		var errMu sync.Mutex
		var firstErr error
		recordErr := func(e error) {
			if e == nil {
				return
			}
			errMu.Lock()
			if firstErr == nil {
				firstErr = e
			}
			errMu.Unlock()
		}
		results := make([]bool, len(pages))
		for idx, pg := range pages {
			wg.Add(1)
			go func(sql string, arg []interface{}, cont *bool) {
				defer wg.Done()
				defer func() {
					if p := recover(); p != nil {
						recordErr(fmt.Errorf("ChunkWG 协程 panic: %v", p))
					}
				}()
				db := NewOrm(dba.GetISession().GetIEngin())
				db.GetIBinder().SetBindType(OBJECT_STRING)
				_result, _err := db.Query(sql, arg...)
				if _err != nil {
					dba.GetISession().GetIEngin().GetLogger().Error(_err.Error())
					recordErr(_err)
					return
				}
				if len(_result) < 1 {
					return
				}
				if _err = callback(_result); _err != nil {
					recordErr(_err)
					return
				}
				*cont = true
			}(pg.sql, pg.args, &results[idx])
		}
		wg.Wait()
		if firstErr != nil {
			return firstErr
		}
		for _, cont := range results {
			if !cont {
				continue_run = false
				break
			}
		}
	}
	return
}

// ChunkStruct : 同Chunk,只不过不用返回map, 而是绑定数据到传入的对象上
// 这里一定要传入绑定struct
func (dba *Orm) ChunkStruct(limit int, callback func() error) (err error) {
	origin := dba.GetIBinder().GetBindOrigin()
	if origin == nil {
		return errors.New("ChunkStruct 需要先绑定对象, 例如 db.Table(&user{}) 或 db.Table(&[]User{})")
	}
	// 单对象绑定一次只能承载一行, 按 1 条一页处理, 与 Select() 的行为保持一致
	pageLimit := limit
	switch dba.GetIBinder().GetBindType() {
	case OBJECT_STRUCT, OBJECT_MAP, OBJECT_MAP_T:
		pageLimit = 1
	}

	for page := 0; ; page++ {
		dba.ClearBindValues()
		dba.Table(origin).Limit(pageLimit).Offset(page * pageLimit)
		sqlStr, args, buildErr := dba.BuildSql()
		if buildErr != nil {
			return buildErr
		}
		// BuildSql 会把 binder 重置成空 binder, 必须按原始对象重新绑定,
		// 否则查询结果不会写回调用方传入的对象
		dba.GetISession().Bind(origin)
		ibinder := dba.GetIBinder()
		// 清空上一批结果, 避免多次扫描往 slice 里累积;
		// 同时保存快照, 最后一轮没有数据时把调用方的 slice 还原
		var snapshot reflect.Value
		if slice := ibinder.GetBindResultSlice(); slice.IsValid() && slice.CanSet() && slice.Kind() == reflect.Slice {
			snapshot = reflect.MakeSlice(slice.Type(), slice.Len(), slice.Len())
			reflect.Copy(snapshot, slice)
			slice.Set(slice.Slice(0, 0))
		}
		if _, queryErr := dba.GetISession().Query(sqlStr, args...); queryErr != nil {
			return queryErr
		}
		if ibinder.GetBindRowCount() == 0 {
			if snapshot.IsValid() {
				ibinder.GetBindResultSlice().Set(snapshot)
			}
			return nil
		}
		if err = callback(); err != nil {
			return err
		}
	}
}

// loopMaxRounds Loop 的最大轮数。
// Loop 的设计是反复取前 limit 条, 依赖回调把已处理的数据消除掉;
// 回调没做到时会无限循环并持续压库, 这里兜底。
const loopMaxRounds = 100000

// Loop : 同chunk, 不过, 这个是循环的取前limit条数据, 为什么是循环取这些数据呢
// 因为, 我们考虑到一种情况, 那就是where条件如果刚好是要修改的值,
// 那么最后的修改结果因为offset的原因, 只会修改一半, 比如:
// DB().Where("age", 18) ===> DB().Data(gorose.Data{"age":19}).Where().Update()
func (dba *Orm) Loop(limit int, callback func([]Data) error) (err error) {
	var tabname = dba.GetISession().GetIBinder().GetBindName()
	prefix := dba.GetISession().GetIBinder().GetBindPrefix()
	tabname2 := strings.TrimPrefix(tabname, prefix)
	// 先执行一条看看是否报错, 同时设置指定的limit
	result, err := dba.Table(tabname2).Limit(limit).Get()
	if err != nil {
		return
	}
	for round := 0; len(result) > 0; round++ {
		if round >= loopMaxRounds {
			return errors.New("Loop 超过最大轮数, 回调可能没有消除已处理的数据")
		}
		if err = callback(result); err != nil {
			break
		}
		// 同chunk
		dba.ClearBindValues()
		if result, err = dba.Get(); err != nil {
			return
		}
	}
	return
}

// Paginate 自动分页
// @param limit 每页展示数量
// @param current_page 当前第几页, 从1开始
// 以下是laravel的Paginate返回示例
//
//	{
//		"total": 50,
//		"per_page": 15,
//		"current_page": 1,
//		"lastPage": 4,
//		"first_page_url": "http://laravel.app?page=1",
//		"lastPage_url": "http://laravel.app?page=4",
//		"nextPage_url": "http://laravel.app?page=2",
//		"prevPage_url": null,
//		"path": "http://laravel.app",
//		"from": 1,
//		"to": 15,
//		"data":[
//			{
//			// Result Object
//			},
//			{
//			// Result Object
//			}
//		]
//	}
func (dba *Orm) Paginate(page ...int) (res Data, err error) {
	if len(page) > 0 {
		dba.Page(page[0])
	}
	var limit = dba.GetLimit()
	if limit == 0 {
		limit = 15
	}
	var offset = dba.GetOffset()
	var currentPage = int(math.Ceil(float64(offset+1) / float64(limit)))
	//dba.ResetUnion()
	// 统计总量
	tabname := dba.GetISession().GetIBinder().GetBindName()
	prefix := dba.GetISession().GetIBinder().GetBindPrefix()
	where := dba.where
	resData, err := dba.Get()
	//fmt.Println(dba.LastSql())
	if err != nil {
		return
	}

	if resData == nil {
		resData = []Data{}
	}
	dba.offset = 0
	dba.GetISession().GetIBinder().SetBindName(tabname)
	dba.GetISession().GetIBinder().SetBindPrefix(prefix)
	dba.where = where
	count, err := dba.Count()
	//fmt.Println(dba.LastSql())
	if err != nil {
		return
	}
	var lastPage = int(math.Ceil(float64(count) / float64(limit)))
	var nextPage = currentPage + 1
	var prevPage = currentPage - 1
	// 获取结果

	res = Data{
		"total":          count,
		"per_page":       limit,
		"current_page":   currentPage,
		"last_page":      lastPage,
		"first_page_url": 1,
		"last_page_url":  lastPage,
		"next_page_url":  If(nextPage > lastPage, nil, nextPage),
		"prev_page_url":  If(prevPage < 1, nil, prevPage),
		//"data":          dba.GetISession().GetBindAll(),
		"data": resData,
	}
	return
}

// Paginate 自动分页
// @param limit 每页展示数量
// @param current_page 当前第几页, 从1开始
// 以下是laravel的Paginate返回示例
//
//	{
//		"total": 50,
//		"per_page": 15,
//		"current_page": 1,
//		"lastPage": 4,
//		"first_page_url": "http://laravel.app?page=1",
//		"lastPage_url": "http://laravel.app?page=4",
//		"nextPage_url": "http://laravel.app?page=2",
//		"prevPage_url": null,
//		"path": "http://laravel.app",
//		"from": 1,
//		"to": 15,
//		"data":[
//			{
//			// Result Object
//			},
//			{
//			// Result Object
//			}
//		]
//	}
func (dba *Orm) Paginator(page ...int) (res Paginate, err error) {
	if len(page) > 0 {
		dba.Page(page[0])
	}
	var limit = dba.GetLimit()
	if limit == 0 {
		limit = 15
	}
	var offset = dba.GetOffset()
	var currentPage = int(math.Ceil(float64(offset+1) / float64(limit)))
	//dba.ResetUnion()
	// 统计总量
	tabname := dba.GetISession().GetIBinder().GetBindName()
	prefix := dba.GetISession().GetIBinder().GetBindPrefix()
	where := dba.where
	fields := dba.fields
	resData, err1 := dba.Get()
	//fmt.Println(dba.LastSql())
	if err1 != nil {
		err = err1
		return
	}
	dba.offset = 0
	dba.fields = fields
	dba.GetISession().GetIBinder().SetBindName(tabname)
	dba.GetISession().GetIBinder().SetBindPrefix(prefix)
	dba.where = where
	count, err2 := dba.Counts()
	if err2 != nil {
		err = err2
		return
	}
	//fmt.Println(dba.LastSql())

	var lastPage = int(math.Ceil(float64(count) / float64(limit)))
	var nextPage = currentPage + 1
	var prevPage = currentPage - 1
	// 获取结果

	res = Paginate{
		Total:        count,
		PerPage:      limit,
		CurrentPage:  currentPage,
		LastPage:     lastPage,
		FirstPageUrl: 1,
		LastPageUrl:  lastPage,
		NextPageUrl:  If(nextPage > lastPage, nil, nextPage),
		PrevPageUrl:  If(prevPage < 1, nil, prevPage),
		//"data":          dba.GetISession().GetBindAll(),
		Data: resData,
	}
	return
}

// PaginatorWG this is a waitgroup Paginator function might be 20-50% faster than the original one,975ms->756ms
func (dba *Orm) PaginatorWG(page ...int) (res Paginate, err error) {

	if len(page) > 0 {
		dba.Page(page[0])
	}
	var limit = dba.GetLimit()
	if limit == 0 {
		limit = 15
	}
	var offset = dba.GetOffset()
	var currentPage = int(math.Ceil(float64(offset+1) / float64(limit)))
	//dba.ResetUnion()
	// 统计总量
	tabname := dba.GetISession().GetIBinder().GetBindName()
	prefix := dba.GetISession().GetIBinder().GetBindPrefix()
	where := dba.where
	fields := dba.fields

	var resData []Data
	var err1 error

	dba.GetIBinder().SetBindType(OBJECT_STRING)
	dba.ResetTable()
	dba.Table(strings.TrimPrefix(tabname, prefix))
	sqlStr, args, err := dba.BuildSql()
	if err != nil {
		return
	}

	// 计数使用独立的 Orm 实例, 避免两个 goroutine 并发读写同一个 Orm/Session 造成数据竞争
	dbCount := NewOrm(dba.GetISession().GetIEngin())
	dbCount.ResetTable()
	dbCount.Table(strings.TrimPrefix(tabname, prefix))
	var new_fields []string
	for _, field := range fields {
		field_low := strings.ToLower(field)
		if strings.Contains(field_low, "count(") || strings.Contains(field_low, "sum(") ||
			strings.Contains(field_low, "max(") || strings.Contains(field_low, "min(") ||
			strings.Contains(field_low, "avg(") {
			new_fields = append(new_fields, field)
			break
		}
	}
	dbCount.fields = new_fields
	dbCount.where = where
	// join/group/having/distinct 会影响总数, 必须一起复制; 计数不需要排序和分页
	dbCount.join = dba.join
	dbCount.group = dba.group
	dbCount.having = dba.having
	dbCount.distinct = dba.distinct
	dbCount.order = ""
	dbCount.limit = 0
	dbCount.offset = 0

	var wg sync.WaitGroup
	var dataResult struct {
		data []Data
		err  error
	}
	var countResult struct {
		count int64
		err   error
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		defer func() {
			if p := recover(); p != nil {
				dataResult.err = fmt.Errorf("PaginatorWG 查询协程 panic: %v", p)
			}
		}()
		dataResult.data, dataResult.err = dba.Query(sqlStr, args...)
	}()
	go func() {
		defer wg.Done()
		defer func() {
			if p := recover(); p != nil {
				countResult.err = fmt.Errorf("PaginatorWG 计数协程 panic: %v", p)
			}
		}()
		countResult.count, countResult.err = dbCount.Counts()
	}()

	wg.Wait()
	resData = dataResult.data
	err1 = dataResult.err
	count := countResult.count
	err2 := countResult.err
	if err1 != nil {
		err = err1
		return
	}
	if err2 != nil {
		err = err2
		return
	}

	//fmt.Println(dba.LastSql())

	var lastPage = int(math.Ceil(float64(count) / float64(limit)))
	var nextPage = currentPage + 1
	var prevPage = currentPage - 1
	// 获取结果

	res = Paginate{
		Total:        count,
		PerPage:      limit,
		CurrentPage:  currentPage,
		LastPage:     lastPage,
		FirstPageUrl: 1,
		LastPageUrl:  lastPage,
		NextPageUrl:  If(nextPage > lastPage, nil, nextPage),
		PrevPageUrl:  If(prevPage < 1, nil, prevPage),
		//"data":          dba.GetISession().GetBindAll(),
		Data: resData,
	}
	return
}
