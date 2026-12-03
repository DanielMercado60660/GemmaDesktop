//go:build !darwin

package runtimes

import (
	"errors"
	"os"
)

func platformPreflight(Manifest) error {
	return errors.New("managed MLX runtimes require Apple Silicon macOS")
}
func availableDiskBytes(string) (int64, error) {
	return 0, errors.New("managed MLX runtime disk inspection requires macOS")
}
func platformMemoryBytes() int64 { return 0 }
func fileStatReceipt(info os.FileInfo) (FileStatReceipt, bool) {
	return FileStatReceipt{
		Size:            info.Size(),
		Mode:            uint32(info.Mode()),
		ModTimeUnixNano: info.ModTime().UnixNano(),
	}, true
}
