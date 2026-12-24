package service

import (
	"github.com/badhope/astra/setting/operation_setting"
	"github.com/badhope/astra/setting/system_setting"
)

func GetCallbackAddress() string {
	if operation_setting.CustomCallbackAddress == "" {
		return system_setting.ServerAddress
	}
	return operation_setting.CustomCallbackAddress
}
