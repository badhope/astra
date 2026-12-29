package controller

import (
	"html"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	xhtml "golang.org/x/net/html"
)

type astraSearchBucket struct {
	day string
	n   int
}

var (
	astraSearchMu      sync.Mutex
	astraSearchBuckets = map[string]*astraSearchBucket{}
)

func astraRealURL(href string) string {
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

// astraFindResultAnchor 返回第一个标题有效且能解析为真实外链的 <a>。
func astraFindResultAnchor(block *xhtml.Node) (title, realURL string, ok bool) {
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if ok || n == nil {
			return
		}
		if n.Type == xhtml.ElementNode && n.Data == "a" {
			t := astraHTMLNodeText(n)
			if len([]rune(t)) >= 4 {
				if ru := astraRealURL(astraHTMLNodeAttr(n, "href")); ru != "" {
					title, realURL, ok = t, ru, true
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(block)
	return title, realURL, ok
}

// astraExtractSearchResults 使用 WHATWG HTML 解析器从搜索页提取 result-content
// 区块，代替按正则切片 HTML 的实现。
func astraExtractSearchResults(page string, count int) []gin.H {
	results := make([]gin.H, 0, count)
	doc, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		return results
	}
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n == nil || len(results) >= count {
			return
		}
		if n.Type == xhtml.ElementNode && n.Data == "div" && astraHTMLHasClass(n, "result-content") {
			if title, realURL, ok := astraFindResultAnchor(n); ok {
				snippet := strings.TrimSpace(strings.TrimPrefix(astraHTMLNodeText(n), title))
				if idx := strings.Index(snippet, "if(T.stats"); idx > 0 {
					snippet = strings.TrimSpace(snippet[:idx])
				}
				if rs := []rune(snippet); len(rs) > 200 {
					snippet = string(rs[:200]) + "…"
				}
				results = append(results, gin.H{"title": title, "url": realURL, "snippet": snippet})
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return results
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
	astraSearchMu.Lock()
	b := astraSearchBuckets[ip]
	if b == nil || b.day != day {
		b = &astraSearchBucket{day: day}
		astraSearchBuckets[ip] = b
	}
	if b.n >= 200 {
		astraSearchMu.Unlock()
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": "今天的联网搜索次数已用完，明天再来"})
		return
	}
	b.n++
	astraSearchMu.Unlock()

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
	results := astraExtractSearchResults(string(body), count)
	if len(results) == 0 {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"query": q, "results": []gin.H{}}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"query": q, "results": results}})
}
