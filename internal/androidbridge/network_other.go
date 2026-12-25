//go:build !android

package androidbridge

import "github.com/YuanZhe-99/MyGo-Network/nodeid"

func initMyGoNetworkPlatform(func(nodeid.NodeID)) func() {
	return func() {}
}

func refreshNodeIDPlatform() {}

func watchForegroundPlatform(func(bool)) func() {
	return func() {}
}

func closeBridgePlatform() {}

func wakeBridgePlatform() {}
