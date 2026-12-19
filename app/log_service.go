package main

import (
	"github.com/CatSprite-dev/fireball/v2/internal/logging"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// LogService — кнопка «Открыть папку с логом» в настройках.
type LogService struct {
	dir string
}

// OpenLogFolder открывает папку лога в Finder или Проводнике.
func (s *LogService) OpenLogFolder() error {
	if err := application.Get().Browser.OpenFile(s.dir); err != nil {
		return logging.WithoutPath("open log folder", err)
	}
	return nil
}
