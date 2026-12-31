package computer

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	getSystemTimes     = kernel32.NewProc("GetSystemTimes")
	globalMemoryStatus = kernel32.NewProc("GlobalMemoryStatusEx")
)

// allProcessorGroups asks for the processors of the whole machine. Windows keeps more
// than 64 in groups, and a program starts in one of them.
const allProcessorGroups = 0xffff

// system reads the processors and the memory of the machine. A limit of the job that
// this program may run in is not seen.
func (*Meter) system() (processorTime, Amount) {
	return readProcessorTime(), memoryUsage()
}

func readProcessorTime() processorTime {
	read := processorTime{vcpus: float64(runtime.NumCPU())}

	// Where a program may use only some of the processors, the machine's counter says
	// nothing of those.
	if int(windows.GetActiveProcessorCount(allProcessorGroups)) != runtime.NumCPU() {
		return read
	}

	// The time in the kernel has the idle time in it.
	var idle, kernel, user windows.Filetime
	if done, _, _ := getSystemTimes.Call( //nolint:errcheck // 0 says that it failed
		uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)),
	); done == 0 {
		return read
	}

	read.counter = "GetSystemTimes"
	read.available = ticks(kernel) + ticks(user)
	read.used = read.available - ticks(idle)

	return read
}

func ticks(time windows.Filetime) float64 {
	return float64(uint64(time.HighDateTime)<<32 | uint64(time.LowDateTime))
}

// memoryStatus is the system's MEMORYSTATUSEX.
type memoryStatus struct {
	length, load                               uint32
	total, available                           uint64
	totalPageFile, availablePageFile           uint64
	totalVirtual, availableVirtual, extendedBy uint64
}

func memoryUsage() Amount {
	status := memoryStatus{}
	status.length = uint32(unsafe.Sizeof(status))

	//nolint:errcheck // 0 says that it failed
	if done, _, _ := globalMemoryStatus.Call(uintptr(unsafe.Pointer(&status))); done == 0 || status.total == 0 {
		return Amount{}
	}

	return amountOf(status.total, status.total-min(status.available, status.total))
}

// diskUsage is what is in use of the volume that holds a folder, whatever part of it
// this user may take.
func diskUsage(folder string) Amount {
	path, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return Amount{}
	}

	var available, size, free uint64
	if err := windows.GetDiskFreeSpaceEx(path, &available, &size, &free); err != nil || size == 0 {
		return Amount{}
	}

	return amountOf(size, size-min(free, size))
}
