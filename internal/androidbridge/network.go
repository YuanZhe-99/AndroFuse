package androidbridge

import "github.com/YuanZhe-99/MyGo-Network/nodeid"

// InitMyGoNetwork registers AndroFuse's Android platform providers with MyGo-Network
// (`nodeid.RegisterAndroidProvider`, `bridge.RegisterPlatformDialer`, and
// `netaddr.RegisterInterfaceProvider`) and delivers live runtime NodeID convergence
// updates from MyGoIdentityConsensus without restarting the Companion.
// Side effects: On Android registers global MyGo-Network hooks and subscribes to Kotlin events;
// on desktop platforms it is a safe no-op.
func InitMyGoNetwork(onNodeIDChanged func(nodeid.NodeID)) func() {
	return initMyGoNetworkPlatform(onNodeIDChanged)
}

// RefreshNodeID triggers an asynchronous MyGoIdentityConsensus pass on Android so any newly
// installed or updated sibling MyGo app converges immediately.
func RefreshNodeID() {
	refreshNodeIDPlatform()
}
