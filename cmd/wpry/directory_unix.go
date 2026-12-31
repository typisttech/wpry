//go:build unix

package main

import "syscall"

const nonblockFlag = syscall.O_NONBLOCK
