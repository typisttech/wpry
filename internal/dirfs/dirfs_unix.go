//go:build unix

package dirfs

import "syscall"

const nonblockFlag = syscall.O_NONBLOCK
