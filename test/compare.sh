#!/bin/sh
# Puts the Python and Go bridges through the same steps against test/fake_radio.py and a local
# Mosquitto, and compares what each sends to MQTT and to the radio.
# Needs mosquitto, mosquitto_pub/sub, python3 with paho-mqtt, and go. usage: test/compare.sh [PYTHON]
set -e
cd "$(dirname "$0")/.."
PY=${1:-python3}
T=$(mktemp -d)
MQ=18831
mosquitto -p $MQ > "$T/mosquitto.log" 2>&1 &
BROKER=$!
trap 'kill $BROKER $RADIO 2>/dev/null || true' EXIT
cat > "$T/conf" <<C
JVC_MAC="00:11:22:33:44:55"
MQTT_HOST="127.0.0.1"
MQTT_PORT="$MQ"
C
CGO_ENABLED=0 go build -mod=vendor -o "$T/jvc2mqtt" ./cmd/jvc2mqtt
B=jvc2mqtt/car_radio

one() {
	name=$1 port=$3
	shift 4
	"$PY" test/fake_radio.py "$port" "$T/$name.radio" &
	RADIO=$!
	sleep 0.5
	mosquitto_sub -p $MQ -t '#' -v > "$T/$name.all" &
	SUB=$!
	"$@" > "$T/$name.log" 2>&1 &
	BR=$!
	sleep 6
	p() { mosquitto_pub -p $MQ -t "$B/$1/set" -m "$2"; sleep "${3:-1}"; }
	p volume_percent 67 4
	p volume 10 4
	p fader 3
	p balance -2
	p eq_preset JAZZ
	p eq_band_03 -2 0.2
	p eq_band_05 4 3
	p loudness "Level 1"
	p bass_boost "Level 3"
	p bass_extend ON
	p source "BT audio"
	p volume nonsense
	p remote_link OFF 2
	p remote_link ON 8
	kill $BR; wait $BR 2>/dev/null || true
	sleep 0.5
	kill $SUB $RADIO
	mosquitto_sub -p $MQ -t '#' -v -W 1 --retained-only > "$T/$name.retained" 2>/dev/null || true
	# Clear the retained messages for the next run.
	cut -d' ' -f1 "$T/$name.retained" | while read -r t; do mosquitto_pub -p $MQ -t "$t" -r -n; done
}

one py x 18841 -- "$PY" test/run_python_bridge.py "$T/conf" "$T/py.state" 18841
one go x 18842 -- env JVC2MQTT_CONF="$T/conf" JVC2MQTT_STATE="$T/go.state" JVC2MQTT_TEST_RADIO=127.0.0.1:18842 "$T/jvc2mqtt"
"$PY" test/compare.py "$T"
