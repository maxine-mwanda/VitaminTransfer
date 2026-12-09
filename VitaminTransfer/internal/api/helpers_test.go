package api

import (
	"strconv"
	"time"
)

func sleepMs(n int)                          { time.Sleep(time.Duration(n) * time.Millisecond) }
func appendFloat(b []byte, f float64) []byte { return strconv.AppendFloat(b, f, 'f', -1, 64) }
