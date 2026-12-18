module github.com/HomeAssDonkey/jvc2mqtt

go 1.24.1

require (
	github.com/eclipse/paho.mqtt.golang v1.5.0
	golang.org/x/sys v0.36.0
)

require (
	github.com/gorilla/websocket v1.5.3 // indirect
	golang.org/x/net v0.27.0 // indirect
	golang.org/x/sync v0.7.0 // indirect
)

// The same modules from their GitHub mirrors, so the dependencies can be fetched from GitHub alone.
// Everything is in vendor/ already; this matters only when updating one.
replace (
	golang.org/x/net => github.com/golang/net v0.42.0
	golang.org/x/sync => github.com/golang/sync v0.16.0
	golang.org/x/sys => github.com/golang/sys v0.36.0
)
