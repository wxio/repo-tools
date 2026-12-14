//go:build linux

package promptloop

import (
	"os"
	"sync"
	"syscall"
)

type linuxWatcher struct {
	file   *os.File
	events chan struct{}
	once   sync.Once
}

func startDirWatcher(dir string) (dirWatcher, error) {
	var (
		fd  int
		f   *os.File
		w   *linuxWatcher
		err error
	)
	if fd, err = syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK); err != nil {
		return nil, err
	}
	if _, err = syscall.InotifyAddWatch(fd, dir, syscall.IN_CREATE|syscall.IN_MOVED_TO|syscall.IN_CLOSE_WRITE); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	f = os.NewFile(uintptr(fd), "inotify")
	w = &linuxWatcher{
		file:   f,
		events: make(chan struct{}, 1),
	}
	go w.loop()
	return w, nil
}

func (w *linuxWatcher) loop() {
	var (
		buf = make([]byte, 4096)
		n   int
		err error
	)
	for {
		if n, err = w.file.Read(buf); err != nil {
			return
		}
		if n > 0 {
			select {
			case w.events <- struct{}{}:
			default:
			}
		}
	}
}

func (w *linuxWatcher) Events() <-chan struct{} {
	return w.events
}

func (w *linuxWatcher) Close() error {
	var err error
	w.once.Do(func() {
		err = w.file.Close()
	})
	return err
}
