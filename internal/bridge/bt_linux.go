package bridge

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const hciGetDevInfo = 0x800448D3 // _IOR('H', 211, int)

var (
	hciName = regexp.MustCompile(`^hci(\d+)$`)
	macRE   = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)
)

// adapterByIndex is the address of hci<index>, or "" if there is none.
func adapterByIndex(index int) (string, error) {
	fd, err := unix.Socket(unix.AF_BLUETOOTH, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.BTPROTO_HCI)
	if err != nil {
		return "", err
	}
	defer unix.Close(fd)
	var info [128]byte // struct hci_dev_info: u16 id, char name[8], bdaddr, …
	info[0], info[1] = byte(index), byte(index>>8)
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), hciGetDevInfo, uintptr(unsafe.Pointer(&info[0]))); e != 0 {
		if e == unix.ENODEV {
			return "", nil
		}
		return "", e
	}
	a := info[10:16]
	return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", a[5], a[4], a[3], a[2], a[1], a[0]), nil
}

// AdapterAddress is the address of want: a name (hci0, …) or its own address, which stays the same
// when Linux renumbers adapters.
func AdapterAddress(want string) (string, error) {
	if m := hciName.FindStringSubmatch(want); m != nil {
		i, _ := strconv.Atoi(m[1])
		if a, err := adapterByIndex(i); err != nil || a != "" {
			return a, err
		}
	} else if macRE.MatchString(want) {
		for i := range 16 {
			if a, err := adapterByIndex(i); err == nil && a == strings.ToUpper(want) {
				return a, nil
			}
		}
	}
	return "", fmt.Errorf("Bluetooth adapter %s not found", want)
}

func bdaddr(mac string) (a [6]byte) {
	var b [6]byte
	fmt.Sscanf(mac, "%02x:%02x:%02x:%02x:%02x:%02x", &b[0], &b[1], &b[2], &b[3], &b[4], &b[5])
	for i := range 6 {
		a[i] = b[5-i] // the kernel's order is little-endian
	}
	return a
}

// DialRFCOMM opens RFCOMM channel to mac from the adapter at adapterAddr. It always binds: unbound,
// the kernel may pick another adapter.
func DialRFCOMM(mac string, channel int, adapterAddr string, timeout time.Duration) (Conn, error) {
	fd, err := unix.Socket(unix.AF_BLUETOOTH, unix.SOCK_STREAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.BTPROTO_RFCOMM)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (Conn, error) {
		unix.Close(fd)
		return nil, err
	}
	if err := unix.Bind(fd, &unix.SockaddrRFCOMM{Addr: bdaddr(adapterAddr)}); err != nil {
		return fail(err)
	}
	err = unix.Connect(fd, &unix.SockaddrRFCOMM{Addr: bdaddr(mac), Channel: uint8(channel)})
	if err != nil && !errors.Is(err, unix.EINPROGRESS) {
		return fail(err)
	}
	if errors.Is(err, unix.EINPROGRESS) {
		pfd := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
		n, err := unix.Poll(pfd, int(timeout.Milliseconds()))
		if err != nil {
			return fail(err)
		}
		if n == 0 {
			return fail(unix.ETIMEDOUT)
		}
		if soErr, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR); err != nil {
			return fail(err)
		} else if soErr != 0 {
			return fail(unix.Errno(soErr))
		}
	}
	// A non-blocking file goes to Go's poller, so read deadlines work.
	return os.NewFile(uintptr(fd), "rfcomm"), nil
}
