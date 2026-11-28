package main

import (
	"errors"
	"strconv"
)

// 内容区相对整窗的边距（自绘投影占用的透明留白），供窗口命中测试使用。
var contentInset int32

func setContentInset(v int32) { contentInset = v }

func errStr(s string) error { return errors.New(s) }

func ftoa(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

func itoa(prefix string, i int, suffix string) string {
	return prefix + strconv.Itoa(i) + suffix
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }
