package main

// 播放位置记忆：按「路径 + 大小 + 修改时间」记一个秒数，文件换过就自然失效。
// 存在用户配置目录下（Windows: %AppData%\GlassPlayer\resume.json），不污染工程。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type resumeStore struct {
	mu   sync.Mutex
	file string
	pos  map[string]float64
}

func newResumeStore() *resumeStore {
	s := &resumeStore{pos: map[string]float64{}}
	dir, err := os.UserConfigDir()
	if err != nil {
		return s
	}
	s.file = filepath.Join(dir, "GlassPlayer", "resume.json")
	if data, err := os.ReadFile(s.file); err == nil {
		_ = json.Unmarshal(data, &s.pos)
		if s.pos == nil {
			s.pos = map[string]float64{}
		}
	}
	return s
}

func resumeKey(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return path
	}
	return fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().Unix())
}

func (s *resumeStore) get(path string) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pos[resumeKey(path)]
}

func (s *resumeStore) set(path string, sec float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pos[resumeKey(path)] = sec
}

// flush 把内存里的位置写回磁盘。
func (s *resumeStore) flush() {
	if s.file == "" {
		return
	}
	s.mu.Lock()
	data, err := json.MarshalIndent(s.pos, "", "  ")
	s.mu.Unlock()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.file), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(s.file, data, 0o644)
}
