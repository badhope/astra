package controller

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	taskdto "github.com/badhope/astra/dto"
	"github.com/badhope/astra/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestDecideTaskRetryUsesFailureClass(t *testing.T) {
	newCtx := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		return c
	}
	for _, tc := range []struct {
		name string
		err  *taskdto.TaskError
		want service.PolicyDecision
	}{
		{
			name: "rate limit rotates",
			err:  &taskdto.TaskError{StatusCode: http.StatusTooManyRequests, Message: "Rate limit reached", Error: errors.New("Rate limit reached")},
			want: service.PolicyDecision{Action: "retry", Reason: "rate_limit_retry", Source: "failure_class", FailureClass: service.FailureClassRateLimit},
		},
		{
			name: "quota hidden in 400 rotates",
			err:  &taskdto.TaskError{StatusCode: http.StatusBadRequest, Message: "Your credit balance is too low"},
			want: service.PolicyDecision{Action: "retry", Reason: "quota_retry", Source: "failure_class", FailureClass: service.FailureClassQuota},
		},
		{
			name: "caller fault stops",
			err:  &taskdto.TaskError{StatusCode: http.StatusBadRequest, Message: "invalid prompt parameter"},
			want: service.PolicyDecision{Action: "stop", Reason: "caller_fault_stop", Source: "failure_class", FailureClass: service.FailureClassCallerFault},
		},
		{
			name: "timeout stops",
			err:  &taskdto.TaskError{StatusCode: http.StatusRequestTimeout, Message: "request timeout"},
			want: service.PolicyDecision{Action: "stop", Reason: "timeout_stop", Source: "failure_class", FailureClass: service.FailureClassTimeout},
		},
		{
			name: "transient retries",
			err:  &taskdto.TaskError{StatusCode: http.StatusBadGateway, Message: "upstream bad gateway"},
			want: service.PolicyDecision{Action: "retry", Reason: "transient_retry", Source: "failure_class", FailureClass: service.FailureClassTransient},
		},
		{
			name: "local error stops",
			err:  &taskdto.TaskError{StatusCode: http.StatusForbidden, Message: "billing", LocalError: true},
			want: service.PolicyDecision{Action: "stop", Reason: "local_rejection", Source: "system"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, decideTaskRetry(newCtx(), tc.err, 2))
		})
	}
}
