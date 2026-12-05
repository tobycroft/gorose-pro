package gorose

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// IBuilder ...
type IBuilder interface {
	IFieldQuotes
	BuildQuery(orm IOrm) (sqlStr string, args []interface{}, err error)
	BuildExecute(orm IOrm, operType string) (sqlStr string, args []interface{}, err error)
	Clone() IBuilder
	//GetIOrm() IOrm
}

// IFieldQuotes 给系统关键词冲突的字段加引号,如: mysql是反引号, pg是双引号
type IFieldQuotes interface {
	AddFieldQuotes(field string) string
}

// 全局预编译正则: 只初始化一次, 性能提升巨大!!!
var fieldReg = regexp.MustCompile(`^[\w-]+$`)

type FieldQuotesDefault struct {
}

func splitIdentifier(identifier, quote string) ([]string, bool) {
	var parts []string
	start := 0
	quoted := false
	for i := 0; i < len(identifier); i++ {
		if identifier[i] == quote[0] {
			if quoted && i+1 < len(identifier) && identifier[i+1] == quote[0] {
				i++
				continue
			}
			quoted = !quoted
			continue
		}
		if identifier[i] == '.' && !quoted {
			parts = append(parts, identifier[start:i])
			start = i + 1
		}
	}
	if quoted {
		return nil, false
	}
	parts = append(parts, identifier[start:])
	for _, part := range parts {
		if part == "*" {
			continue
		}
		if len(part) > 0 && part[0] == quote[0] {
			closed := false
			for i := 1; i < len(part); i++ {
				if part[i] != quote[0] {
					continue
				}
				if i+1 < len(part) && part[i+1] == quote[0] {
					i++
					continue
				}
				if i != len(part)-1 {
					return nil, false
				}
				closed = true
				break
			}
			if !closed {
				return nil, false
			}
			continue
		}
		if !fieldReg.MatchString(part) {
			return nil, false
		}
	}
	return parts, true
}

func quoteIdentifier(identifier, quote string) string {
	parts, ok := splitIdentifier(identifier, quote)
	if !ok {
		return quote + strings.ReplaceAll(identifier, quote, quote+quote) + quote
	}
	for i, part := range parts {
		if part != "*" && (len(part) == 0 || part[0] != quote[0]) {
			parts[i] = quote + part + quote
		}
	}
	return strings.Join(parts, ".")
}

func validIdentifier(identifier string) bool {
	for _, quote := range []string{"`", `"`} {
		parts, ok := splitIdentifier(identifier, quote)
		if !ok || len(parts) == 0 {
			continue
		}
		valid := true
		for _, part := range parts {
			if part == "" || part == "*" {
				valid = false
				break
			}
		}
		if valid {
			return true
		}
	}
	return false
}

func splitTableReference(table string) []string {
	var parts []string
	start := 0
	var quote byte
	for i := 0; i < len(table); i++ {
		char := table[i]
		if quote != 0 {
			if char != quote {
				continue
			}
			if i+1 < len(table) && table[i+1] == quote {
				i++
				continue
			}
			quote = 0
			continue
		}
		if char == '`' || char == '"' {
			quote = char
			continue
		}
		if char == ' ' || char == '\t' || char == '\n' || char == '\r' {
			if i > start {
				parts = append(parts, table[start:i])
			}
			for i+1 < len(table) && (table[i+1] == ' ' || table[i+1] == '\t' || table[i+1] == '\n' || table[i+1] == '\r') {
				i++
			}
			start = i + 1
		}
	}
	if start < len(table) {
		parts = append(parts, table[start:])
	}
	return parts
}

func quoteTableReference(table string, quoteField func(string) string, raw bool) string {
	if raw {
		return table
	}
	parts := splitTableReference(table)
	switch len(parts) {
	case 0:
		return quoteField("")
	case 1:
		return quoteField(table)
	case 2:
		return quoteField(parts[0]) + " AS " + quoteField(parts[1])
	case 3:
		if strings.EqualFold(parts[1], "AS") {
			return quoteField(parts[0]) + " AS " + quoteField(parts[2])
		}
	}
	return quoteField(table)
}

func (FieldQuotesDefault) AddFieldQuotes(field string) string {
	return quoteIdentifier(field, "`")
}

func (FieldQuotesDefault) AddFieldQuotesOracle(field string) string {
	return quoteIdentifier(field, `"`)
}

// validBracketIdentifier 判断片段是否为结构良好的 [identifier]。
// 必须整体以 [ 开头、] 结尾, 且内部不含裸 [ / 裸 ], 也不含分号、引号、
// 反引号或控制字符。只有通过校验的片段才允许原样返回, 其余一律走整体转义,
// 否则 "[a] or 1=1 --[b]" 这类片段会闭合括号后逃逸成注入。
func validBracketIdentifier(part string) bool {
	if len(part) < 3 || part[0] != '[' || part[len(part)-1] != ']' {
		return false
	}
	inner := part[1 : len(part)-1]
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		switch {
		case c == '[':
			return false
		case c == ']':
			// 内部 ] 只能是转义对 ]]
			if i+1 >= len(inner) || inner[i+1] != ']' {
				return false
			}
			i++
		case c < 0x20 || c == 0x7f:
			return false
		case c == ';' || c == '\'' || c == '"' || c == '`':
			return false
		}
	}
	return true
}

// quoteBracketIdentifier 按 MSSQL 的 [identifier] 规则引用字段, 内部的 ] 转义为 ]]。
func quoteBracketIdentifier(identifier string) string {
	var parts []string
	start, depth := 0, 0
	for i := 0; i < len(identifier); i++ {
		switch identifier[i] {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case '.':
			if depth == 0 {
				parts = append(parts, identifier[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, identifier[start:])
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if part == "*" {
			parts[i] = part
			continue
		}
		if strings.HasPrefix(part, "[") && strings.HasSuffix(part, "]") && len(part) > 2 {
			// 只接受结构良好的方括号标识符, 否则落到下方整体转义,
			// 避免 "[a] or 1=1 --[b]" 原样透传闭合括号造成注入
			if validBracketIdentifier(part) {
				continue
			}
		}
		parts[i] = "[" + strings.ReplaceAll(part, "]", "]]") + "]"
	}
	return strings.Join(parts, ".")
}

// splitTopLevel 按分隔符切分 SQL 片段, 括号和引号内部的分隔符不参与切分。
func splitTopLevel(s string, sep byte) []string {
	var parts []string
	start, depth := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				if i+1 < len(s) && s[i+1] == quote {
					i++
					continue
				}
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		default:
			if c == sep && depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, s[start:])
}

// isPlainIdentifier 判断片段是否为可直接加引号的(可限定)字段名。
func isPlainIdentifier(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	for _, q := range []string{"`", `"`} {
		if parts, ok := splitIdentifier(s, q); ok && len(parts) > 0 {
			return true
		}
	}
	return false
}

// dangerousSQLKeywords 用于阻断在原始片段中夹带新语句或高开销函数。
var dangerousSQLKeywords = regexp.MustCompile(`(?i)(^|[^a-zA-Z0-9_])(select|insert|update|delete|drop|alter|create|truncate|union|into|values|exec|execute|call|grant|revoke|declare|waitfor|sleep|benchmark|load_file|outfile|dumpfile|pg_sleep)([^a-zA-Z0-9_]|$)`)

// validateSQLFragment 校验 Fields/Group/Having/Order 等原始 SQL 片段。
// 这些位置不能用绑定参数保护, 因此只接受不含引号、注释、分号和语句关键字的表达式。
func validateSQLFragment(name, fragment string) error {
	if strings.TrimSpace(fragment) == "" {
		return nil
	}
	for i := 0; i < len(fragment); i++ {
		c := fragment[i]
		if c < 0x20 || c == 0x7f || c == ';' || c == '\\' {
			return fmt.Errorf("%s 含控制字符、分号或转义符", name)
		}
		if c == '\'' || c == '"' || c == '`' {
			// 允许成对的简单标识符引用(如内部生成的 sum(`age`)), 不允许字符串字面量或混入表达式
			j := i + 1
			for j < len(fragment) && fragment[j] != c {
				j++
			}
			if j >= len(fragment) {
				return fmt.Errorf("%s 引号不匹配", name)
			}
			for _, r := range fragment[i+1 : j] {
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_.*", r) {
					return fmt.Errorf("%s 引号内含非法字符", name)
				}
			}
			i = j
		}
	}
	if strings.Contains(fragment, "--") || strings.Contains(fragment, "/*") ||
		strings.Contains(fragment, "*/") || strings.Contains(fragment, "#") {
		return fmt.Errorf("%s 含 SQL 注释", name)
	}
	depth := 0
	for _, c := range fragment {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return fmt.Errorf("%s 括号不匹配", name)
			}
		}
	}
	if depth != 0 {
		return fmt.Errorf("%s 括号不匹配", name)
	}
	for _, c := range fragment {
		// ? 与 : 用于 SubWhere 中的绑定占位符(mysql 的 ? / oracle 的 :N),
		// 二者均无法闭合引号或开启注释, 不影响其余边界校验
		if unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune("_.*,()+-<>=!%|&?'\": `", c) {
			continue
		}
		return fmt.Errorf("%s 含不允许的字符 %q", name, c)
	}
	if dangerousSQLKeywords.MatchString(fragment) {
		return fmt.Errorf("%s 含不允许的 SQL 关键字", name)
	}
	return nil
}

// validateSQLFragments 成对校验片段名与片段内容。
func validateSQLFragments(pairs ...string) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		if err := validateSQLFragment(pairs[i], pairs[i+1]); err != nil {
			return err
		}
	}
	return nil
}
