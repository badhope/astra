package controller

import (
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type xjSearchBucket struct {
	day string
	n   int
}

var (
	xjSearchMu      sync.Mutex
	xjSearchBuckets = map[string]*xjSearchBucket{}
	xjTagRe         = regexp.MustCompile(`(?s)<[^>]+>`)
	xjScriptRe      = regexp.MustCompile(`(?s)<script.*?</script>|<style.*?</style>`)
	xjAnchorRe      = regexp.MustCompile(`(?s)<a\s[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	xjSpacesRe      = regexp.MustCompile(`\s+`)
)

func xjCleanText(s string) string {
	s = html.UnescapeString(s)
	s = xjScriptRe.ReplaceAllString(s, " ")
	s = xjTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	if i := strings.Index(s, "<"); i >= 0 {
		s = s[:i]
	}
	s = xjSpacesRe.ReplaceAllString(strings.TrimSpace(s), " ")
	return s
}

func xjRealURL(href string) string {
	href = html.UnescapeString(strings.TrimSpace(href))
	if strings.HasPrefix(href, "/") {
		href = "https://so.toutiao.com" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	raw := u.Query().Get("url")
	if raw == "" {
		if strings.HasPrefix(href, "http") && !strings.Contains(href, "so.toutiao.com/search/jump") {
			return href
		}
		return ""
	}
	inner, err := url.Parse(raw)
	if err == nil {
		if h5 := inner.Query().Get("h5_url"); h5 != "" {
			return h5
		}
	}
	return raw
}

// SearchWeb 站内联网搜索：服务端代理头条搜索网页版，返回标题/链接/摘要，供对话页「联网搜索」使用。
func SearchWeb(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if q == "" || len([]rune(q)) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "搜索词不能为空，且不超过 200 字"})
		return
	}
	count := 6
	if v, err := strconv.Atoi(c.DefaultQuery("count", "6")); err == nil && v > 0 {
		count = v
	}
	if count > 8 {
		count = 8
	}

	ip := c.ClientIP()
	day := time.Now().Format("2006-01-02")
	xjSearchMu.Lock()
	b := xjSearchBuckets[ip]
	if b == nil || b.day != day {
		b = &xjSearchBucket{day: day}
		xjSearchBuckets[ip] = b
	}
	if b.n >= 200 {
		xjSearchMu.Unlock()
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": "今天的联网搜索次数已用完，明天再来"})
		return
	}
	b.n++
	xjSearchMu.Unlock()

	endpoint := "https://so.toutiao.com/search?keyword=" + url.QueryEscape(q)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": "联网搜索暂时不可用"})
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": "联网搜索请求失败，请稍后重试"})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": "联网搜索上游返回异常"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": "联网搜索结果读取失败"})
		return
	}
	page := string(body)
	starts := xjAnchorRe.FindAllStringIndex(page, -1)
	_ = starts

	results := make([]gin.H, 0, count)
	blockRe := regexp.MustCompile(`<div class="result-content"`)
	locs := blockRe.FindAllStringIndex(page, -1)
	for i := 0; i < len(locs) && len(results) < count; i++ {
		start := locs[i][0]
		end := len(page)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		} else if start+30000 < end {
			end = start + 30000
		}
		block := page[start:end]
		anchors := xjAnchorRe.FindAllStringSubmatchIndex(block, 5)
		if len(anchors) == 0 {
			continue
		}
		title := ""
		realURL := ""
		anchorEnd := 0
		for _, m := range anchors {
			href := block[m[2]:m[3]]
			inner := block[m[4]:m[5]]
			t := xjCleanText(inner)
			if len([]rune(t)) < 4 {
				continue
			}
			ru := xjRealURL(href)
			if ru == "" {
				continue
			}
			title = t
			realURL = ru
			anchorEnd = m[1]
			break
		}
		if title == "" || realURL == "" {
			continue
		}
		tail := block[anchorEnd:]
		if len(tail) > 4000 {
			tail = tail[:4000]
		}
		snippet := xjCleanText(tail)
		if idx := strings.Index(snippet, "if(T.stats"); idx > 0 {
			snippet = strings.TrimSpace(snippet[:idx])
		}
		if rs := []rune(snippet); len(rs) > 200 {
			snippet = string(rs[:200]) + "…"
		}
		results = append(results, gin.H{"title": title, "url": realURL, "snippet": snippet})
	}

	if len(results) == 0 {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"query": q, "results": []gin.H{}}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"query": q, "results": results}})
}
