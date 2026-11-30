package gorose

import (
	"regexp"
	"strings"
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
