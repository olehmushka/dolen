#!/bin/sh
# Builds the broker's password file from MQTT_USER / MQTT_PASSWORD at start,
# inside the container only, so no hashed or plain password lives in the repo.
set -eu

: "${MQTT_USER:?MQTT_USER is not set}"
: "${MQTT_PASSWORD:?MQTT_PASSWORD is not set}"

dir=/mosquitto/passwd
mkdir -p "$dir"
rm -f "$dir/passwd"
touch "$dir/passwd"
chmod 0700 "$dir/passwd"
mosquitto_passwd -b "$dir/passwd" "$MQTT_USER" "$MQTT_PASSWORD"
chown -R mosquitto:mosquitto "$dir" /mosquitto/data

exec mosquitto -c /mosquitto/config/mosquitto.conf
