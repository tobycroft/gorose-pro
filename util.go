package gorose

import (
	"log"
	"math/rand"
	"os"
	"path"
	"reflect"
	"strings"
	"sync"
	"time"
)

// tagNameCache 按 (类型, tag名) 缓存 getTagName 的反射解析结果
var tagNameCache sync.Map

func getRandomInt(num int) int {
	// Go 1.20+ 全局 rand 源自动随机播种, 每次手动 Seed 反而引入锁争用与相同种子问题
	return rand.Intn(num)
}

func structForScan(u interface{}) []interface{} {
	val := reflect.Indirect(reflect.ValueOf(u))
	v := make([]interface{}, 0)
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		fieldType := val.Type().Field(i)
		// 未导出字段无法作为扫描目标, 强行取地址会 panic; 同时保持与 getTagName 的字段顺序一致
		if fieldType.PkgPath != "" || fieldType.Tag.Get(getTagname()) == getIgnorename() {
			continue
		}
		if valueField.CanAddr() && valueField.CanInterface() {
			v = append(v, valueField.Addr().Interface())
		}
	}
	return v
}

// StructToMap this will be deprecated after v1.15.0 please use StructToMapV2
func StructToMap(obj interface{}) map[string]interface{} {
	ty := reflect.TypeOf(obj)
	v := reflect.ValueOf(obj)
	if ty == nil {
		return map[string]interface{}{}
	}
	if ty.Kind() == reflect.Ptr {
		ty, v = ty.Elem(), v.Elem()
	}
	if ty.Kind() != reflect.Struct {
		return map[string]interface{}{}
	}

	var data = make(map[string]interface{})
	for i := 0; i < ty.NumField(); i++ {
		if ty.Field(i).PkgPath != "" || !v.Field(i).CanInterface() {
			continue
		}
		data[ty.Field(i).Name] = v.Field(i).Interface()
	}
	return data
}

// getTagName 获取结构体中Tag的值，如果没有tag则返回字段值
// 结果按 (类型, tag名) 缓存, 同一结构体类型只解析一次反射
func getTagName(structName interface{}, tagstr string) []string {
	// 获取type
	tag := reflect.TypeOf(structName)
	// 如果是反射Ptr类型, 就获取他的 element type
	if tag.Kind() == reflect.Ptr {
		tag = tag.Elem()
	}

	// 判断是否是struct
	if tag.Kind() != reflect.Struct {
		log.Println("Check type error not Struct")
		return nil
	}

	var cacheKey = struct {
		typ    reflect.Type
		tag    string
		ignore string
	}{tag, tagstr, getIgnorename()}
	if cached, ok := tagNameCache.Load(cacheKey); ok {
		// 返回副本, 防止调用方修改缓存
		src := cached.([]string)
		dst := make([]string, len(src))
		copy(dst, src)
		return dst
	}

	// 获取字段数量
	fieldNum := tag.NumField()
	ignoreName := getIgnorename()
	result := make([]string, 0, fieldNum)
	for i := 0; i < fieldNum; i++ {
		// 未导出字段不作为查询列, 与 structForScan 保持一致
		if tag.Field(i).PkgPath != "" {
			continue
		}
		// tag 名字
		tagName := tag.Field(i).Tag.Get(tagstr)
		if tagName != ignoreName {
			// tag为-时, 不解析
			if tagName == "-" || tagName == "" {
				// 字段名字
				tagName = tag.Field(i).Name
			}
			result = append(result, tagName)
		}
	}
	tagNameCache.Store(cacheKey, result)

	// 返回副本, 防止调用方修改缓存
	dst := make([]string, len(result))
	copy(dst, result)
	return dst
}

// If : ternary operator (三元运算)
// condition:比较运算
// trueVal:运算结果为真时的值
// falseVal:运算结果为假时的值
// return: 由于不知道传入值的类型, 所有, 必须在接收结果时, 指定对应的值类型
func If(condition bool, trueVal, falseVal interface{}) interface{} {
	if condition {
		return trueVal
	}
	return falseVal
}

// InArray :给定元素值 是否在 指定的数组中
func inArray(needle, hystack interface{}) bool {
	nt := New(needle)
	for _, item := range New(hystack).Slice() {
		if strings.EqualFold(nt.String(), item.String()) {
			return true
		}
	}
	return false
}

func withRunTimeContext(closer func(), callback func(time.Duration)) {
	// 记录开始时间
	start := time.Now()
	closer()
	timeduration := time.Since(start)
	//log.Println("执行完毕,用时:", timeduration.Seconds(),timeduration.Seconds()>1.1)
	callback(timeduration)
}

// leadingSQLKeyword 跳过空白与前置 SQL 注释, 返回语句的首个关键字(小写)。
// Session.Execute 用它判断是否为只读语句, 避免 /*...*/ 或 -- 前缀绕过。
func leadingSQLKeyword(sql string) string {
	i := 0
	for i < len(sql) {
		c := sql[i]
		// 空白
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		// 块注释 /* ... */
		if c == '/' && i+1 < len(sql) && sql[i+1] == '*' {
			end := strings.Index(sql[i+2:], "*/")
			if end < 0 {
				return ""
			}
			i += 2 + end + 2
			continue
		}
		// 行注释 -- ... 到行尾
		if c == '-' && i+1 < len(sql) && sql[i+1] == '-' {
			end := strings.IndexAny(sql[i+2:], "\r\n")
			if end < 0 {
				return ""
			}
			i += 2 + end
			continue
		}
		break
	}
	start := i
	for i < len(sql) {
		c := sql[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			i++
			continue
		}
		break
	}
	return strings.ToLower(sql[start:i])
}

func readFile(filepath string) *os.File {
	file, err := os.OpenFile(filepath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		// 目录不存在时先创建目录再重试
		_ = os.MkdirAll(path.Dir(filepath), 0700)
		file, err = os.OpenFile(filepath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
		if err != nil {
			return nil
		}
	}
	return file
}
