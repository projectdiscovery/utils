//go:build !linux

package memguardian

import (
	"errors"

	"github.com/shirou/gopsutil/mem"
)

// TODO: replace with native syscall
func getSysInfo() (*SysInfo, error) {
	vms, err := mem.VirtualMemory()
	if err != nil {
		return nil, err
	}
	// not every platform fills these
	if vms.Available == 0 && vms.UsedPercent == 0 {
		return nil, errors.New("the available RAM is unknown")
	}
	si := &SysInfo{
		totalRam:    vms.Total,
		freeRam:     vms.Available,
		SharedRam:   vms.Shared,
		TotalSwap:   vms.SwapTotal,
		FreeSwap:    vms.SwapFree,
		Unit:        1,
		usedPercent: vms.UsedPercent,
	}

	return si, nil
}
