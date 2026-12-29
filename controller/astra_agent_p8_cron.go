package controller

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// astraCronParser 采用 robfig/cron 的标准 5 段解析器（分 时 日 月 周），同时接受
// @daily/@weekly 等描述符和 @every 时长；Next() 的日期/星期组合规则与旧手写实现一致。
var astraCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

var astraCronDowNames = map[string]int{
	"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
}

// astraCronDowValue 解析星期字段里的单个值，7 表示周日。
func astraCronDowValue(token string) (int, bool) {
	token = strings.ToLower(strings.TrimSpace(token))
	if v, ok := astraCronDowNames[token]; ok {
		return v, true
	}
	n, err := strconv.Atoi(token)
	if err != nil || n < 0 || n > 7 {
		return 0, false
	}
	return n, true
}

func astraCronDowPart(start, end, step int, isRange, hasStep bool) string {
	if !isRange {
		if hasStep {
			return fmt.Sprintf("%d/%d", start, step)
		}
		return strconv.Itoa(start)
	}
	if hasStep {
		return fmt.Sprintf("%d-%d/%d", start, end, step)
	}
	return fmt.Sprintf("%d-%d", start, end)
}

// astraNormalizeCronDow 把「7 = 周日」和 fri-sun 这类跨周写法归一成 robfig/cron 只认的 0-6（0 = 周日）。
func astraNormalizeCronDow(field string) (string, error) {
	field = strings.ToLower(strings.TrimSpace(field))
	if field == "" {
		return "", fmt.Errorf("cron 字段为空")
	}
	parts := strings.Split(field, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return "", fmt.Errorf("cron 字段包含空项")
		}
		base, step, hasStep := part, 1, false
		if idx := strings.Index(part, "/"); idx >= 0 {
			n, err := strconv.Atoi(part[idx+1:])
			if err != nil || n <= 0 {
				return "", fmt.Errorf("cron 步长无效：%s", part)
			}
			base, step, hasStep = part[:idx], n, true
		}
		if base == "*" || base == "?" {
			out = append(out, part)
			continue
		}
		startTok, endTok, isRange := base, "", false
		if idx := strings.Index(base, "-"); idx > 0 {
			startTok, endTok, isRange = base[:idx], base[idx+1:], true
		}
		start, ok := astraCronDowValue(startTok)
		if !ok {
			return "", fmt.Errorf("无法解析 %q", strings.TrimSpace(startTok))
		}
		if !isRange {
			if start == 7 {
				start = 0
			}
			out = append(out, astraCronDowPart(start, 0, step, false, hasStep))
			continue
		}
		end, ok := astraCronDowValue(endTok)
		if !ok {
			return "", fmt.Errorf("无法解析 %q", strings.TrimSpace(endTok))
		}
		if end < start {
			// fri-sun 这类跨周写法按 start..7（7 即周日 0）处理
			end = 7
		}
		if end == 7 {
			if start > 6 {
				out = append(out, "0")
				continue
			}
			// start..6 的有效部分；步长正好踩到 7 时再补一个周日 0
			out = append(out, astraCronDowPart(start, 6, step, true, hasStep))
			if (7-start)%step == 0 {
				out = append(out, "0")
			}
			continue
		}
		out = append(out, astraCronDowPart(start, end, step, true, hasStep))
	}
	return strings.Join(out, ","), nil
}

func astraNormalizeCronExpr(expr string) (string, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return "", fmt.Errorf("cron 表达式不能为空")
	}
	if strings.HasPrefix(expr, "@") {
		return strings.ToLower(expr), nil
	}
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return "", fmt.Errorf("cron 表达式需要 5 个字段：分 时 日 月 周（例如 0 9 * * 1-5）")
	}
	dow, err := astraNormalizeCronDow(fields[4])
	if err != nil {
		return "", fmt.Errorf("星期字段无效：%v", err)
	}
	fields[4] = dow
	return strings.Join(fields, " "), nil
}

func astraAgentCronNext(expr string, after time.Time) (time.Time, error) {
	normalized, err := astraNormalizeCronExpr(expr)
	if err != nil {
		return time.Time{}, err
	}
	schedule, err := astraCronParser.Parse(normalized)
	if err != nil {
		return time.Time{}, fmt.Errorf("cron 表达式无效：%v", err)
	}
	next := schedule.Next(after)
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("cron 表达式在可预见时间内没有下一次执行时间")
	}
	return next, nil
}

func astraAgentCronNextUnix(expr string, now time.Time) (int64, error) {
	next, err := astraAgentCronNext(expr, now)
	if err != nil {
		return 0, err
	}
	return next.Unix(), nil
}
