package common

import "context"

type requestIDContextKey struct{}
type relayStopChanContextKey struct{}

// WithRequestID stores the request id under a private context key so it cannot
// collide with arbitrary string keys from other packages.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDContextKey{}, id)
}

func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, _ := ctx.Value(requestIDContextKey{}).(string); id != "" {
		return id
	}
	// 兼容 gin.Context（c.Set(common.RequestIdKey, ...)）与历史调用方写入的
	// 同名请求头键；新代码统一使用 WithRequestID。
	id, _ := ctx.Value(RequestIdKey).(string)
	return id
}

func WithRelayStopChan(ctx context.Context, ch chan bool) context.Context {
	return context.WithValue(ctx, relayStopChanContextKey{}, ch)
}

func RelayStopChanFromContext(ctx context.Context) (chan bool, bool) {
	if ctx == nil {
		return nil, false
	}
	ch, ok := ctx.Value(relayStopChanContextKey{}).(chan bool)
	return ch, ok
}
