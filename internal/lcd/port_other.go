//go:build !linux

package lcd

import "errors"

// OpenSerial is only implemented on Linux. Other systems can still render previews.
func OpenSerial(string) (Port, error) {
	return nil, errors.New("lcd: the serial port driver is only implemented on Linux")
}
