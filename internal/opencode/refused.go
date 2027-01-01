package opencode

import "syscall"

func syscallECONNREFUSED() error { return syscall.ECONNREFUSED }
