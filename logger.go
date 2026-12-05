package gorose

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// LogLevel 日志级别
type LogLevel uint

const (
	// LOG_SQL ...
	LOG_SQL LogLevel = iota
	// LOG_SLOW ...
	LOG_SLOW
	// LOG_ERROR ...
	LOG_ERROR
)

// String ...
func (l LogLevel) String() string {
	switch l {
	case LOG_SQL:
		return "SQL"
	case LOG_SLOW:
		return "SLOW"
	case LOG_ERROR:
		return "ERROR"
	}
	return ""
}

// LogOption ...
type LogOption struct {
	FilePath     string
	EnableSqlLog bool
	// 是否记录慢查询, 默认0s, 不记录, 设置记录的时间阀值, 比如 1, 则表示超过1s的都记录
	EnableSlowLog  float64
	EnableErrorLog bool
	// MaxFileSize 单个日志文件大小上限(字节), 默认 32MiB; 超过后轮转为 .1 文件
	MaxFileSize int64
}

// Logger ...
type Logger struct {
	filePath string
	sqlLog   bool
	slowLog  float64
	//infoLog  bool
	errLog bool
	// mu 保护 logFiles 的并发写入
	mu sync.Mutex
	// logFiles 缓存已打开的日志文件句柄, 避免每条日志都 Open/Close
	logFiles map[string]*os.File
	// maxSize 单个日志文件大小上限
	maxSize int64
}

var _ ILogger = (*Logger)(nil)

// var onceLogger sync.Once
var logger *Logger

const defaultMaxLogSize = 32 << 20

// normalizeLogDir 拒绝包含 .. 的路径, 避免日志写入任意目录
func normalizeLogDir(dir string) string {
	if dir == "" {
		return "./"
	}
	// 必须在 Clean 之前检查, Clean 会把 "a/.." 折叠掉从而掩盖穿越意图
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		if part == ".." {
			log.Println("gorose: 日志目录含 .., 已回退到当前目录:", dir)
			return "./"
		}
	}
	return filepath.Clean(dir)
}

// NewLogger ...
func NewLogger(o *LogOption) *Logger {
	//onceLogger.Do(func() {
	logger = &Logger{filePath: "./", maxSize: defaultMaxLogSize}
	if o != nil {
		if o.FilePath != "" {
			logger.filePath = normalizeLogDir(o.FilePath)
		}
		logger.sqlLog = o.EnableSqlLog
		logger.slowLog = o.EnableSlowLog
		logger.errLog = o.EnableErrorLog
		if o.MaxFileSize > 0 {
			logger.maxSize = o.MaxFileSize
		}
	}
	//})
	return logger
}

// DefaultLogger ...
func DefaultLogger() func(e *Engin) {
	return func(e *Engin) {
		e.logger = NewLogger(&LogOption{})
	}
}

// EnableSqlLog ...
func (l *Logger) EnableSqlLog() bool {
	return l.sqlLog
}

// EnableErrorLog ...
func (l *Logger) EnableErrorLog() bool {
	return l.errLog
}

// EnableSlowLog ...
func (l *Logger) EnableSlowLog() float64 {
	return l.slowLog
}

// Slow ...
func (l *Logger) Slow(sqlStr string, runtime time.Duration) {
	if l.EnableSlowLog() > 0 && runtime.Seconds() > l.EnableSlowLog() {
		l.write(LOG_SLOW, "gorose_slow", sqlStr, runtime.String())
	}
}

// Sql ...
func (l *Logger) Sql(sqlStr string, runtime time.Duration) {
	if l.EnableSqlLog() {
		l.write(LOG_SQL, "gorose_sql", sqlStr, runtime.String())
	}
}

// Error ...
func (l *Logger) Error(msg string) {
	if l.EnableErrorLog() {
		l.write(LOG_ERROR, "gorose", msg, "0")
	}
}

// Close 关闭全部已打开的日志文件句柄
func (l *Logger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, f := range l.logFiles {
		if f != nil {
			_ = f.Close()
		}
		delete(l.logFiles, key)
	}
}

// rotate 轮转单个日志文件, 调用方必须持有 l.mu
func (l *Logger) rotate(key string, f *os.File) *os.File {
	if f != nil {
		_ = f.Close()
	}
	backup := key + ".1"
	_ = os.Remove(backup)
	_ = os.Rename(key, backup)
	file, err := os.OpenFile(key, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		return nil
	}
	return file
}

// sanitizeLogMessage 转义换行与控制字符, 避免 SQL 片段里的 \n 伪造日志行
func sanitizeLogMessage(msg string) string {
	if !strings.ContainsAny(msg, "\r\n") {
		return msg
	}
	replacer := strings.NewReplacer("\r\n", `\n`, "\r", `\r`, "\n", `\n`)
	return replacer.Replace(msg)
}

func (l *Logger) write(ll LogLevel, filename string, msg string, runtime string) {
	now := time.Now()
	date := now.Format("20060102")
	datetime := now.Format("2006-01-02 15:04:05")
	content := fmt.Sprintf("[%v] [%v] %v --- %v\n", ll.String(), datetime, runtime, sanitizeLogMessage(msg))

	l.mu.Lock()
	defer l.mu.Unlock()
	key := filepath.Join(l.filePath, date+"_"+filename+".log")
	f := l.logFiles[key]
	// 跨天后关闭并移除旧句柄, 避免每天泄漏文件描述符
	for oldKey, oldFile := range l.logFiles {
		if oldKey == key {
			continue
		}
		if oldFile != nil {
			_ = oldFile.Close()
		}
		delete(l.logFiles, oldKey)
	}
	if f == nil {
		f = readFile(key)
		if f == nil {
			log.Println("gorose: 打开日志文件失败:", key)
			return
		}
		if l.logFiles == nil {
			l.logFiles = make(map[string]*os.File)
		}
		l.logFiles[key] = f
	}
	if info, err := f.Stat(); err == nil && info.Size() > l.maxSize {
		f = l.rotate(key, f)
		if f == nil {
			log.Println("gorose: 轮转日志文件失败:", key)
			delete(l.logFiles, key)
			return
		}
		l.logFiles[key] = f
	}
	_, _ = f.WriteString(content)
}
