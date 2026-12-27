//go:build linux

package memguardian

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func getSysInfo() (*SysInfo, error) {
	return getSysInfoFrom("/proc/meminfo")
}

func getSysInfoFrom(memInfoPath string) (*SysInfo, error) {
	var sysInfo syscall.Sysinfo_t
	err := syscall.Sysinfo(&sysInfo)
	if err != nil {
		return nil, err
	}

	unit := uint64(sysInfo.Unit)
	si := &SysInfo{
		Uptime:    int64(sysInfo.Uptime),
		totalRam:  uint64(sysInfo.Totalram) * unit,
		freeRam:   (uint64(sysInfo.Freeram) + uint64(sysInfo.Bufferram)) * unit,
		SharedRam: uint64(sysInfo.Sharedram) * unit,
		BufferRam: uint64(sysInfo.Bufferram) * unit,
		TotalSwap: uint64(sysInfo.Totalswap) * unit,
		FreeSwap:  uint64(sysInfo.Freeswap) * unit,
		Unit:      1,
	}

	// sysinfo has no value for the page cache, which the kernel gives back when
	// a process needs the memory
	if total, available, err := readMemInfo(memInfoPath); err == nil {
		si.totalRam, si.freeRam = total, available
	}

	return si, nil
}

// readMemInfo returns the total and the available RAM in bytes. Both come from
// the same file, because in a container it can differ from sysinfo.
func readMemInfo(path string) (total, available uint64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		_ = f.Close()
	}()

	values := map[string]uint64{}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		// MemAvailable:   12345678 kB
		fields := strings.Fields(scanner.Text())
		if len(fields) != 3 || fields[2] != "kB" {
			continue
		}
		if value, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
			values[fields[0]] = value * 1024
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, 0, err
	}

	total, hasTotal := values["MemTotal:"]
	available, hasAvailable := values["MemAvailable:"]
	if !hasTotal || !hasAvailable || total == 0 || available > total {
		return 0, 0, fmt.Errorf("no usable MemTotal and MemAvailable in %s", path)
	}
	return total, available, nil
}
