//go:build linux

package memguardian

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func getSysInfo() (*SysInfo, error) {
	return getSysInfoForPaths("/proc/self/cgroup", "/sys/fs/cgroup")
}

func getSysInfoForPaths(procCgroupPath, cgroupRoot string) (*SysInfo, error) {
	si, err := getSysInfoFrom("/proc/meminfo")
	if err != nil {
		return nil, err
	}

	// an unreadable cgroup leaves the host values, so the guard keeps running
	used, limit, limited, err := cgroupMemoryUsage(procCgroupPath, cgroupRoot, si.TotalRam())
	if err == nil && limited {
		si.totalRam, si.freeRam = limit, limit-used
	}

	return si, nil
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

func cgroupMemoryUsage(procCgroupPath, cgroupRoot string, hostTotal uint64) (uint64, uint64, bool, error) {
	data, err := os.ReadFile(procCgroupPath)
	if os.IsNotExist(err) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, fmt.Errorf("read process cgroup: %w", err)
	}

	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		group := strings.TrimPrefix(filepath.Clean("/"+parts[2]), "/")
		if parts[0] == "0" && parts[1] == "" {
			groupDir, mountRoot, err := cgroupMountPath(procCgroupPath, "/"+group, "cgroup2", "", cgroupRoot)
			if err != nil {
				return 0, 0, false, err
			}
			used, limit, limited, err := memoryUsageFromHierarchy(
				groupDir, mountRoot,
				"memory.current", "memory.max", "memory.stat",
				"inactive_file", hostTotal,
			)
			if err != nil || limited {
				return used, limit, limited, err
			}
			continue
		}
		for _, controller := range strings.Split(parts[1], ",") {
			if controller == "memory" {
				root := filepath.Join(cgroupRoot, "memory")
				groupDir, mountRoot, err := cgroupMountPath(procCgroupPath, "/"+group, "cgroup", "memory", root)
				if err != nil {
					return 0, 0, false, err
				}
				return memoryUsageFromHierarchy(
					groupDir, mountRoot,
					"memory.usage_in_bytes", "memory.limit_in_bytes", "memory.stat",
					"total_inactive_file", hostTotal,
				)
			}
		}
	}
	return 0, 0, false, nil
}

func cgroupMountPath(procCgroupPath, groupPath, fsType, controller, fallbackRoot string) (string, string, error) {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(procCgroupPath), "mountinfo"))
	if os.IsNotExist(err) {
		return filepath.Join(fallbackRoot, groupPath), fallbackRoot, nil
	}
	if err != nil {
		return "", "", fmt.Errorf("read process mountinfo: %w", err)
	}

	for _, line := range strings.Split(string(data), "\n") {
		sections := strings.SplitN(line, " - ", 2)
		if len(sections) != 2 {
			continue
		}
		mount := strings.Fields(sections[0])
		filesystem := strings.Fields(sections[1])
		if len(mount) < 5 || len(filesystem) < 3 || filesystem[0] != fsType {
			continue
		}
		if controller != "" && !strings.Contains(","+filesystem[2]+",", ","+controller+",") {
			continue
		}
		mountRoot, rootErr := strconv.Unquote("\"" + mount[3] + "\"")
		mountPoint, pointErr := strconv.Unquote("\"" + mount[4] + "\"")
		if rootErr != nil || pointErr != nil {
			continue
		}
		relative, err := filepath.Rel(mountRoot, groupPath)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			continue
		}
		return filepath.Join(mountPoint, relative), mountPoint, nil
	}
	return filepath.Join(fallbackRoot, groupPath), fallbackRoot, nil
}

func memoryUsageFromHierarchy(groupDir, rootDir, currentName, limitName, statName, inactiveFileKey string, hostTotal uint64) (uint64, uint64, bool, error) {
	rootDir = filepath.Clean(rootDir)
	groupDir = filepath.Clean(groupDir)
	var selectedUsed, selectedLimit uint64
	var limited bool
	var firstErr error
	for {
		used, limit, hasLimit, err := memoryUsageFromFiles(
			filepath.Join(groupDir, currentName),
			filepath.Join(groupDir, limitName),
			filepath.Join(groupDir, statName),
			inactiveFileKey,
		)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if err == nil && hasLimit && limit < hostTotal && (!limited || float64(used)/float64(limit) > float64(selectedUsed)/float64(selectedLimit)) {
			selectedUsed, selectedLimit, limited = used, limit, true
		}
		if groupDir == rootDir {
			break
		}
		parent := filepath.Dir(groupDir)
		if parent == groupDir || (parent != rootDir && !strings.HasPrefix(parent, rootDir+string(filepath.Separator))) {
			break
		}
		groupDir = parent
	}
	if !limited {
		return 0, 0, false, firstErr
	}
	return selectedUsed, selectedLimit, true, nil
}

func memoryUsageFromFiles(currentPath, limitPath, statPath, inactiveFileKey string) (uint64, uint64, bool, error) {
	limitData, err := os.ReadFile(limitPath)
	if os.IsNotExist(err) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, fmt.Errorf("read cgroup memory limit: %w", err)
	}
	limitText := strings.TrimSpace(string(limitData))
	if limitText == "max" {
		return 0, 0, false, nil
	}
	limit, err := strconv.ParseUint(limitText, 10, 64)
	if err != nil {
		return 0, 0, false, fmt.Errorf("parse cgroup memory limit: %w", err)
	}
	// cgroup v1 reports "no limit" as PAGE_COUNTER_MAX pages, close to 1<<63
	if limit >= 1<<60 {
		return 0, 0, false, nil
	}
	if limit == 0 {
		return 0, 0, false, fmt.Errorf("cgroup memory limit is zero")
	}

	currentData, err := os.ReadFile(currentPath)
	if err != nil {
		return 0, 0, false, fmt.Errorf("read cgroup memory usage: %w", err)
	}
	current, err := strconv.ParseUint(strings.TrimSpace(string(currentData)), 10, 64)
	if err != nil {
		return 0, 0, false, fmt.Errorf("parse cgroup memory usage: %w", err)
	}
	// gVisor has no memory.stat, so its inactive memory counts as zero
	statData, err := os.ReadFile(statPath)
	if err != nil && !os.IsNotExist(err) {
		return 0, 0, false, fmt.Errorf("read cgroup memory stats: %w", err)
	}
	var inactive uint64
	for _, line := range strings.Split(string(statData), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != inactiveFileKey {
			continue
		}
		inactive, err = strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, 0, false, fmt.Errorf("parse cgroup inactive memory: %w", err)
		}
		break
	}
	if inactive > current {
		inactive = current
	}
	used := current - inactive
	if used > limit {
		used = limit
	}
	return used, limit, true, nil
}
