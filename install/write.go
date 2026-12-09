package install

import (
	"os"
	"path/filepath"
)

const (
	keepOwner       = -1
	rootUID         = 0
	grafanaUID      = 472
	mysqlUID        = 999
	controlplaneUID = 10001
	queuedUID       = 10002
	exporterUID     = 65534
	readableByOwner = 0o400
	privateFileMode = 0o600
	privateDirMode  = 0o700
)

func writeOwned(target string, body []byte, mode os.FileMode, uid int, chown Owner) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".writing-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := fill(tmp, body, mode, uid, chown); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}

func fill(tmp *os.File, body []byte, mode os.FileMode, uid int, chown Owner) error {
	defer tmp.Close()
	if _, err := tmp.Write(body); err != nil {
		return err
	}
	if err := own(tmp.Name(), uid, chown); err != nil {
		return err
	}
	return tmp.Chmod(mode)
}

func own(path string, uid int, chown Owner) error {
	if uid == keepOwner {
		return nil
	}
	return chown(path, uid, uid)
}

func privateDir(dir string, uid int, chown Owner) error {
	if err := os.MkdirAll(dir, privateDirMode); err != nil {
		return err
	}
	if err := own(dir, uid, chown); err != nil {
		return err
	}
	return os.Chmod(dir, privateDirMode)
}
