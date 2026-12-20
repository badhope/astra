package controller

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type xjCronSpec struct {
	minute [60]bool
	hour   [24]bool
	dom    [32]bool
	month  [13]bool
	dow    [7]bool // 0 = Sunday
	domAny bool
	dowAny bool
}

var xjCronPresets = map[string]string{
	"@yearly":   "0 0 1 1 *",
	"@annually": "0 0 1 1 *",
	"@monthly":  "0 0 1 * *",
	"@weekly":   "0 0 * * 0",
	"@daily":    "0 0 * * *",
	"@midnight": "0 0 * * *",
	"@hourly":   "0 * * * *",
}

var xjCronMonthNames = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

var xjCronDayNames = map[string]int{
	"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
}

func xjAgentParseCronField(field string, min, max int, names map[string]int, allowDow7 bool) ([]int, bool, error) {
	field = strings.ToLower(strings.TrimSpace(field))
	if field == "" {
		return nil, false, fmt.Errorf("cron 字段为空")
	}
	if field == "*" {
		out := make([]int, 0, max-min+1)
		for i := min; i <= max; i++ {
			out = append(out, i)
		}
		return out, true, nil
	}
	parseVal := func(s string) (int, error) {
		s = strings.ToLower(strings.TrimSpace(s))
		if v, ok := names[s]; ok {
			return v, nil
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return 0, fmt.Errorf("无法解析 %q", s)
		}
		if allowDow7 && n == 7 {
			n = 0
		}
		if n < min || n > max {
			return 0, fmt.Errorf("值 %d 超出范围 %d-%d", n, min, max)
		}
		return n, nil
	}
	seen := map[int]bool{}
	addRange := func(start, end, step int) error {
		if step <= 0 {
			return fmt.Errorf("步长必须大于 0")
		}
		if start > end {
			return fmt.Errorf("范围起点不能大于终点")
		}
		for v := start; v <= end; v += step {
			val := v
			if allowDow7 && val == 7 {
				val = 0
			}
			seen[val] = true
		}
		return nil
	}
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, false, fmt.Errorf("cron 字段包含空项")
		}
		step := 1
		base := part
		if idx := strings.Index(part, "/"); idx >= 0 {
			base = part[:idx]
			st, err := strconv.Atoi(part[idx+1:])
			if err != nil || st <= 0 {
				return nil, false, fmt.Errorf("cron 步长无效：%s", part)
			}
			step = st
		}
		if base == "*" {
			if err := addRange(min, max, step); err != nil {
				return nil, false, err
			}
			continue
		}
		if idx := strings.Index(base, "-"); idx > 0 {
			start, err := parseVal(base[:idx])
			if err != nil {
				return nil, false, err
			}
			end, err := parseVal(base[idx+1:])
			if err != nil {
				return nil, false, err
			}
			if allowDow7 && end == 0 && strings.Contains(base[idx+1:], "7") {
				end = 7
			}
			if end < start && allowDow7 {
				// 支持 fri-sun 这类跨周表达：按 5-7 处理（7 映射回 0）
				end = 7
			}
			if err := addRange(start, end, step); err != nil {
				return nil, false, err
			}
			continue
		}
		v, err := parseVal(base)
		if err != nil {
			return nil, false, err
		}
		if step > 1 {
			upper := max
			if err := addRange(v, upper, step); err != nil {
				return nil, false, err
			}
		} else {
			seen[v] = true
		}
	}
	if len(seen) == 0 {
		return nil, false, fmt.Errorf("cron 字段没有有效值")
	}
	out := make([]int, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	// 排序保证调试输出稳定
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, false, nil
}

func xjAgentParseCron(expr string) (*xjCronSpec, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, fmt.Errorf("cron 表达式不能为空")
	}
	if preset, ok := xjCronPresets[strings.ToLower(expr)]; ok {
		expr = preset
	}
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron 表达式需要 5 个字段：分 时 日 月 周（例如 0 9 * * 1-5）")
	}
	spec := &xjCronSpec{}
	var vals []int
	var err error
	if vals, _, err = xjAgentParseCronField(fields[0], 0, 59, nil, false); err != nil {
		return nil, fmt.Errorf("分钟字段无效：%v", err)
	}
	for _, v := range vals {
		spec.minute[v] = true
	}
	if vals, _, err = xjAgentParseCronField(fields[1], 0, 23, nil, false); err != nil {
		return nil, fmt.Errorf("小时字段无效：%v", err)
	}
	for _, v := range vals {
		spec.hour[v] = true
	}
	if vals, spec.domAny, err = xjAgentParseCronField(fields[2], 1, 31, nil, false); err != nil {
		return nil, fmt.Errorf("日期字段无效：%v", err)
	}
	for _, v := range vals {
		spec.dom[v] = true
	}
	if vals, _, err = xjAgentParseCronField(fields[3], 1, 12, xjCronMonthNames, false); err != nil {
		return nil, fmt.Errorf("月份字段无效：%v", err)
	}
	for _, v := range vals {
		spec.month[v] = true
	}
	if vals, spec.dowAny, err = xjAgentParseCronField(fields[4], 0, 6, xjCronDayNames, true); err != nil {
		return nil, fmt.Errorf("星期字段无效：%v", err)
	}
	for _, v := range vals {
		spec.dow[v] = true
	}
	return spec, nil
}

func (s *xjCronSpec) Next(after time.Time) time.Time {
	loc := after.Location()
	t := after.Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(4, 0, 0)
	for !t.After(limit) {
		if !s.month[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		domMatch := s.dom[t.Day()]
		dowMatch := s.dow[int(t.Weekday())]
		dayMatch := true
		switch {
		case s.domAny && s.dowAny:
			dayMatch = true
		case s.domAny:
			dayMatch = dowMatch
		case s.dowAny:
			dayMatch = domMatch
		default:
			// 标准 cron：日期和星期都限制时满足任一即可。
			dayMatch = domMatch || dowMatch
		}
		if !dayMatch {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !s.hour[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !s.minute[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

func xjAgentCronNext(expr string, after time.Time) (time.Time, error) {
	spec, err := xjAgentParseCron(expr)
	if err != nil {
		return time.Time{}, err
	}
	next := spec.Next(after)
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("cron 表达式在可预见时间内没有下一次执行时间")
	}
	return next, nil
}

func xjAgentCronNextUnix(expr string, now time.Time) (int64, error) {
	next, err := xjAgentCronNext(expr, now)
	if err != nil {
		return 0, err
	}
	return next.Unix(), nil
}
