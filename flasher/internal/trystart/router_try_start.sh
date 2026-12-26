#!/bin/sh
# Prepares one start of a temporary OpenWrt on the ZTE MF297D.
#
# ZTE2WRT runs this on the stock firmware. It writes, in this order,
#   1. the image into a new UBI volume "openwrt_try" in free space,
#   2. a start command into the bootloader settings (0:APPSBLENV).
# The stock volumes stay untouched. The bootloader erases its settings before it
# starts OpenWrt, and without settings it starts the stock firmware.
#
# An interruption is harmless at any point: a half-written start command has no
# valid checksum, which counts as "without settings" too.
#
# usage: router_try_start.sh check|write IMAGE_SIZE IMAGE_MD5 ENV_MD5 OLD_ENV_MD5 UBOOT_MD5 UBOOT_1_MD5
#        router_try_start.sh remove

set -eu
trap '' HUP
PATH=/sbin:/usr/sbin:/bin:/usr/bin
export PATH

MODE="$1"
IMAGE=/tmp/openwrt-try.itb
ENV=/tmp/openwrt-try.env
ENV_DEV=/dev/mtd10
ENV_SIZE=262144
LEB=126976
VOLUME=openwrt_try
UBI=/sys/class/ubi

fail() { echo "FAIL: $*" >&2; exit 1; }
sum() { md5sum | cut -d' ' -f1; }
vol() { cat "$UBI/ubi0_$1/$2" 2>/dev/null || echo unknown; }
env_sum() { head -c "$ENV_SIZE" "$ENV_DEV" | sum; }

drop_volume() {
	[ "$(vol 4 name)" = "$VOLUME" ] || return 0
	ubirmvol /dev/ubi0 -N "$VOLUME"
}
stock_ok() {
	id=0
	for name in kernel wifi_fw bt_fw ubi_rootfs; do
		[ "$(vol $id name)" = "$name" ] && [ "$(vol $id corrupted)" = 0 ] && [ "$(vol $id upd_marker)" = 0 ] || return 1
		id=$((id + 1))
	done
}
stock_state() {
	for id in 0 1 2 3; do echo "$id $(vol $id reserved_ebs) $(vol $id data_bytes)"; done
	head -c "$(vol 0 data_bytes)" /dev/ubi0_0 | sum
	head -c "$(vol 3 data_bytes)" /dev/ubi0_3 | sum
}

if [ "$MODE" = remove ]; then
	drop_volume || fail "could not remove the volume $VOLUME"
	echo REMOVED
	exit 0
fi
IMAGE_SIZE="$2"; IMAGE_MD5="$3"; ENV_MD5="$4"; OLD_ENV_MD5="$5"; UBOOT_MD5="$6"; UBOOT_1_MD5="$7"

for tool in ubimkvol ubirmvol ubiupdatevol mtd flash_erase md5sum head cut grep tr; do
	type "$tool" >/dev/null 2>&1 || fail "the stock firmware has no $tool"
done
for line in 'mtd10: 00080000 00020000 "0:APPSBLENV"' 'mtd11: 00140000 00020000 "0:APPSBL"' \
	'mtd12: 00140000 00020000 "0:APPSBL_1"' 'mtd21: 03a00000 00020000 "rootfs"'; do
	grep -q "^$line\$" /proc/mtd || fail "partition not found: $line"
done
[ $(($(cat /sys/class/mtd/mtd10/flags) & 0x400)) -ne 0 ] || fail "the bootloader settings are write-protected"
bad="$(cat /sys/class/mtd/mtd10/bad_blocks 2>/dev/null || echo 0)"
[ "$bad" = 0 ] || fail "the bootloader settings have $bad bad blocks"
[ "$(sum <"$ENV_DEV")" = "$OLD_ENV_MD5" ] || fail "the bootloader settings have changed since they were read"
[ "$(sum </dev/mtd11)" = "$UBOOT_MD5" ] && [ "$(sum </dev/mtd12)" = "$UBOOT_1_MD5" ] ||
	fail "the bootloader differs from the backup"

[ "$(cat $UBI/ubi0/mtd_num)" = 21 ] || fail "ubi0 is not on the rootfs partition"
[ "$(vol 0 usable_eb_size)" = "$LEB" ] || fail "unexpected UBI block size"
stock_ok || fail "unexpected or damaged stock volumes"
free="$(cat $UBI/ubi0/avail_eraseblocks)"
case "$(cat $UBI/ubi0/volumes_count) $(vol 4 name)" in
	"4 unknown") ;;
	"5 $VOLUME") free=$((free + $(vol 4 reserved_ebs))) ;; # from an earlier attempt
	*) fail "there are more UBI volumes than expected" ;;
esac
need=$(((IMAGE_SIZE + LEB - 1) / LEB))
[ "$free" -ge "$need" ] || fail "the image needs $need UBI blocks, only $free are free"
echo "CHECK_OK: the image needs $need of $free free UBI blocks"
[ "$MODE" = write ] || exit 0

[ "$(sum <"$IMAGE")" = "$IMAGE_MD5" ] || fail "the image was not copied correctly"
[ "$(sum <"$ENV")" = "$ENV_MD5" ] || fail "the bootloader settings were not copied correctly"
before="$(stock_state)"

drop_volume || fail "could not remove the volume of an earlier attempt"
ubimkvol /dev/ubi0 -n 4 -N "$VOLUME" -t static -S "$need" >/dev/null || fail "could not create the UBI volume"
sleep 1 # the device file appears in the background
[ -c /dev/ubi0_4 ] || mknod /dev/ubi0_4 c $(tr : ' ' <"$UBI/ubi0_4/dev") || fail "no device file for the UBI volume"
written=0
for attempt in 1 2 3; do
	echo "Writing the temporary OpenWrt into free space (attempt $attempt)..."
	if ubiupdatevol /dev/ubi0_4 "$IMAGE" && [ "$(vol 4 corrupted) $(vol 4 upd_marker)" = "0 0" ] &&
		[ "$(head -c "$IMAGE_SIZE" /dev/ubi0_4 | sum)" = "$IMAGE_MD5" ]; then
		written=1
		break
	fi
done
if [ "$written" != 1 ] || ! stock_ok || [ "$(stock_state)" != "$before" ]; then
	drop_volume || true
	fail "the image could not be verified. The bootloader settings were not changed, the stock firmware still starts"
fi
sync

echo "Writing the start command into the bootloader settings..."
if mtd -q write "$ENV" "$ENV_DEV" && [ "$(env_sum)" = "$ENV_MD5" ]; then
	sync
	rm -f "$IMAGE"
	echo "TRY_READY"
	exit 0
fi

# Without valid settings the bootloader uses its built-in ones, which start the
# stock firmware. Make sure that nothing half-written stays behind.
blank="$(head -c "$ENV_SIZE" /dev/zero | tr '\000' '\377' | sum)"
for attempt in 1 2 3; do
	flash_erase -q "$ENV_DEV" 0 2 && [ "$(env_sum)" = "$blank" ] && break
done
drop_volume || true
if [ "$(env_sum)" = "$blank" ]; then
	fail "the start command could not be written. The bootloader settings are empty now, the stock firmware still starts"
fi
fail "the bootloader settings could not be written or erased. Keep the router powered on and ask for help"
