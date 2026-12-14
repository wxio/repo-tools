//go:build !linux

package promptloop

type pollOnlyWatcher struct{}

func startDirWatcher(string) (dirWatcher, error) {
	return pollOnlyWatcher{}, nil
}

func (pollOnlyWatcher) Events() <-chan struct{} {
	return nil
}

func (pollOnlyWatcher) Close() error {
	return nil
}
