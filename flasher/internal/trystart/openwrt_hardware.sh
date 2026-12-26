#!/bin/sh
# Reads what works on the running OpenWrt. ZTE2WRT compares the MD5 sums with
# the backup and hides the addresses before it writes the report.
# usage: openwrt_hardware.sh ENV_MTD MTD...

env="$1"
shift
echo "ENV_MD5 $(head -c 262144 "/dev/$env" | md5sum | cut -d' ' -f1)"
for mtd in "$@"; do
	echo "MTD_MD5 $mtd $(md5sum <"/dev/$mtd" | cut -d' ' -f1)"
done

echo "== System"
. /etc/openwrt_release
echo "$DISTRIB_DESCRIPTION, Linux $(uname -r), up $(cut -d. -f1 /proc/uptime) s"
if grep -q ' /overlay ' /proc/mounts; then echo "installed"; else echo "running from memory"; fi
grep -E 'MemTotal|MemAvailable' /proc/meminfo
echo "LEDs: $(ls /sys/class/leds | tr '\n' ' ')"

echo "== Network ports"
for port in lan1 lan2 lan3 wan; do
	dev=/sys/class/net/$port
	if [ ! -d "$dev" ]; then
		echo "$port: missing"
	elif [ "$(cat $dev/carrier 2>/dev/null)" = 1 ]; then
		echo "$port: $(cat $dev/speed) Mbit/s, $(cat $dev/address)"
	else
		echo "$port: no link, $(cat $dev/address)"
	fi
done

echo "== Wi-Fi"
[ -e /sys/class/ieee80211/phy0 ] || echo "no Wi-Fi found"
for phy in $(ls /sys/class/ieee80211 2>/dev/null); do
	band="$(iw phy "$phy" info | awk '/\* 2412/ {b = b " 2.4 GHz"} /\* 5180/ {b = b " 5 GHz"} END {print b}')"
	echo "$phy:$band, $(cat "/sys/class/ieee80211/$phy/macaddress")"
	if iw phy "$phy" interface add zte2wrt0 type managed 2>/dev/null; then
		ip link set zte2wrt0 up
		echo "$phy: $(timeout 30 iw dev zte2wrt0 scan 2>&1 | grep -c '^BSS') networks nearby"
		iw dev zte2wrt0 del
	else
		echo "$phy: scan not possible"
	fi
done

echo "== LTE modem"
for id in /sys/bus/usb/devices/*/idVendor; do
	[ "$(cat "$id" 2>/dev/null)" = 19d2 ] && echo "USB 19d2:$(cat "${id%idVendor}idProduct")"
done
echo "Ports: $(ls /dev/cdc-wdm* /dev/ttyUSB* 2>/dev/null | tr '\n' ' ')"
if [ -c /dev/cdc-wdm0 ]; then
	for query in get-serving-system get-signal-info; do
		timeout 20 uqmi -s -t 5000 -d /dev/cdc-wdm0 "--$query"
	done
fi

echo "== Kernel log"
dmesg
echo "== End"
