package main

import (
	"fmt"
	"math"
)

func clamp01(f float64) float64 {
	if math.IsNaN(f) {
		return 0
	}
	return min(max(f, 0), 1)
}

// pct 把 0–1 的比例写成百分数。
func pct(f float64) string { return fmt.Sprintf("%.0f%%", clamp01(f)*100) }

func fmtBytes(b float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for b >= 1024 && i < len(units)-1 {
		b /= 1024
		i++
	}
	switch {
	case i == 0:
		return fmt.Sprintf("%.0f %s", b, units[i])
	case b < 10:
		return fmt.Sprintf("%.1f %s", b, units[i])
	}
	return fmt.Sprintf("%.0f %s", b, units[i])
}

func fmtRate(b float64) string { return fmtBytes(b) + "/s" }

func fmtUptime(sec uint64) string {
	d, h, m := sec/86400, sec%86400/3600, sec%3600/60
	switch {
	case d > 0:
		return fmt.Sprintf("%d 天 %d 小时", d, h)
	case h > 0:
		return fmt.Sprintf("%d 小时 %d 分", h, m)
	}
	return fmt.Sprintf("%d 分钟", m)
}
