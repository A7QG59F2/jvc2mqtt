// jvc2mqtt is the JVC KD-SX38MBT as Home Assistant entities over MQTT, as one program with nothing to
// install beside it. It runs on any Linux with Bluetooth near the radio: an Odroid, or an Echo with TECHO5.
// Same settings, topics and entities as bridge/jvc2mqtt.py.
package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/HomeAssDonkey/jvc2mqtt/internal/bridge"
)

var version = "dev"

func env(name, or string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return or
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	log.SetFlags(0)
	conf := env("JVC2MQTT_CONF", "/etc/jvc2mqtt/jvc2mqtt.conf")
	paths := bridge.Paths{
		Conf:         conf,
		MQTTPassword: env("JVC2MQTT_MQTT_PASSWORD", filepath.Join(filepath.Dir(conf), "mqtt-password")),
		State:        env("JVC2MQTT_STATE", "/var/lib/jvc2mqtt/state.json"),
	}
	var dial bridge.Dialer
	if addr := os.Getenv("JVC2MQTT_TEST_RADIO"); addr != "" {
		// For tests only: a simulated radio over TCP in place of Bluetooth.
		dial = func(string, int, string) (bridge.Conn, error) { return net.Dial("tcp", addr) }
	}
	b, err := bridge.New(paths, dial)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	b.Run(ctx)
}
