package main

// mpv 的渲染回调来自 mpv 自己的线程，这里只置一个原子标志，由主线程消费。

/*
#include <stdint.h>
extern void glassUpdateNotify(void);
*/
import "C"

import "sync/atomic"

var renderPending int32

//export glassUpdateNotify
func glassUpdateNotify() {
	atomic.StoreInt32(&renderPending, 1)
}
