package indexer

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	syncDebounce = 750 * time.Millisecond
	syncInterval = 5 * time.Minute
)

// Run 监听 Markdown 和目录变更，定期补扫漏掉的事件及未成功的同步。
func (idx *Indexer) Run(ctx context.Context) {
	changed := make(chan struct{}, 1)
	root, err := filepath.Abs(idx.contentDir)
	if err != nil {
		log.Printf("[WARN] 无法解析文章目录，将使用定期同步: %v", err)
	} else if watcher, err := fsnotify.NewWatcher(); err != nil {
		log.Printf("[WARN] 无法启动文章目录监听，将使用定期同步: %v", err)
	} else {
		watcherCtx, cancel := context.WithCancel(ctx)
		watchDone := make(chan struct{})
		go func() {
			defer close(watchDone)
			watchContent(watcherCtx, watcher, root, changed)
		}()
		defer func() {
			cancel()
			<-watchDone
		}()
	}

	ticker := time.NewTicker(syncInterval)
	defer ticker.Stop()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
			timer.Reset(syncDebounce)
		case <-ticker.C:
			timer.Reset(0)
		case <-timer.C:
			res, err := idx.SyncAll(ctx, false)
			if ctx.Err() != nil {
				return
			}
			switch {
			case err != nil:
				log.Printf("[WARN] 知识库同步失败: %v", err)
			case len(res.Errors) > 0:
				log.Printf("[WARN] 知识库同步部分失败: indexed=%d, errors=%d, first=%s", res.Indexed, len(res.Errors), res.Errors[0])
			case res.Indexed > 0:
				log.Printf("[OK] 知识库向量同步完成: indexed=%d, skipped=%d", res.Indexed, res.Skipped)
			}
		}
	}
}

func watchContent(ctx context.Context, watcher *fsnotify.Watcher, root string, changed chan<- struct{}) {
	signalChange := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	refresh := make(chan struct{}, 1)
	eventsDone := make(chan struct{})
	// Windows 上注册新的目录时仍需持续读取文件事件。
	go func() {
		defer close(eventsDone)
		readWatchEvents(watcher, root, refresh, signalChange)
	}()
	defer func() {
		_ = watcher.Close()
		<-eventsDone
	}()

	watchTree := func(dir string) {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.IsDir() {
				if err := watcher.Add(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
					log.Printf("[WARN] 无法监听文章子目录 %s: %v", path, err)
				}
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) && ctx.Err() == nil {
			log.Printf("[WARN] 无法扫描监听目录 %s: %v", dir, err)
		}
	}
	refreshWatches := func() {
		if err := watcher.Add(filepath.Dir(root)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("[WARN] 无法监听文章父目录: %v", err)
		}
		watchTree(root)
	}

	refreshWatches()
	// 补做监听注册期间发生的变更。
	signalChange()
	ticker := time.NewTicker(syncInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-eventsDone:
			return
		case <-ticker.C:
			refreshWatches()
		case <-refresh:
			refreshWatches()
			signalChange()
		}
	}
}

func readWatchEvents(watcher *fsnotify.Watcher, root string, refresh chan<- struct{}, signalChange func()) {
	refreshWatches := func() {
		select {
		case refresh <- struct{}{}:
		default:
		}
	}
	for {
		select {
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			log.Printf("[WARN] 文章目录监听异常: %v", err)
			refreshWatches()
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			rel, err := filepath.Rel(root, event.Name)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			if event.Has(fsnotify.Create) {
				if info, err := os.Lstat(event.Name); err == nil && info.IsDir() {
					refreshWatches()
				}
			}
			if event.Has(fsnotify.Create|fsnotify.Rename|fsnotify.Remove) ||
				(event.Has(fsnotify.Write) && strings.EqualFold(filepath.Ext(event.Name), ".md")) {
				signalChange()
			}
		}
	}
}
