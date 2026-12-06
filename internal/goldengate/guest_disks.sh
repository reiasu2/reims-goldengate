
plist_value() { plutil -extract "$1" raw -expect "$2" -o - -; }
disk_error() { die "GG_DISK_IDENTITY: $*"; }

physical_stores() {
    local container=$1 listing count i store info whole
    [[ $container =~ ^disk[0-9]+$ ]] || return 1
    listing=$(diskutil apfs list -plist "$container") || return 1
    [[ $(plist_value Containers array <<< "$listing") == 1 &&
       $(plist_value Containers.0.ContainerReference string <<< "$listing") == "$container" ]] || return 1
    count=$(plist_value Containers.0.PhysicalStores array <<< "$listing") || return 1
    [[ $count =~ ^[1-9][0-9]*$ ]] || return 1
    for ((i=0; i<count; i++)); do
        store=$(plist_value "Containers.0.PhysicalStores.$i.DeviceIdentifier" string <<< "$listing") || return 1
        [[ $store =~ ^disk[0-9]+(s[0-9]+)?$ ]] || return 1
        info=$(diskutil info -plist "$store") || return 1
        whole=$(plist_value ParentWholeDisk string <<< "$info") || return 1
        [[ $whole =~ ^disk[0-9]+$ ]] || return 1
        [[ $store == "$whole" || $store == "$whole"s* ]] || return 1
        printf '%s\n' "$whole"
    done
}

root_disks() {
    local point info container
    for point in / /System/Volumes/Data; do
        info=$(diskutil info -plist "$point") || return 1
        [[ $(plist_value MountPoint string <<< "$info") == "$point" ]] || return 1
        container=$(plist_value APFSContainerReference string <<< "$info") || return 1
        physical_stores "$container" || return 1
    done
}

read_marker() {
    sudo -n dd if="/dev/r$1" bs=512 skip=128 count=1 2>/dev/null | LC_ALL=C hexdump -v -e '1/1 "%02x"'
}

find_disks() {
    local wanted=$1 retry=${2:-0} attempt=0 max_attempts=1 last_err=''
    local roots listing count i key disk content parts mark role gib serial info actual
    local scratch_match target_match
    if [[ $retry == 1 ]]; then
        max_attempts=15
    fi
    while (( attempt < max_attempts )); do
        attempt=$((attempt + 1))
        scratch_match=''
        target_match=''
        last_err=''
        if ! roots=$(root_disks | sort -u); then
            last_err='could not resolve all startup System and Data physical stores'
        elif [[ -z $roots ]]; then
            last_err='startup disk exclusion set is empty'
        elif ! listing=$(diskutil list -plist internal physical); then
            last_err='could not list internal physical disks'
        elif ! count=$(plist_value AllDisksAndPartitions array <<< "$listing") || [[ ! $count =~ ^[1-9][0-9]*$ ]]; then
            last_err='no internal physical disks'
        else
            for ((i=0; i<count; i++)); do
                key=AllDisksAndPartitions.$i
                disk=$(plist_value "$key.DeviceIdentifier" string <<< "$listing") || disk_error 'missing whole disk identifier'
                [[ $disk =~ ^disk[0-9]+$ ]] || disk_error 'invalid whole disk identifier'
                if grep -Fxq -- "$disk" <<< "$roots"; then continue; fi
                content=$(plist_value "$key.Content" string <<< "$listing" 2>/dev/null || true)
                parts=$(plist_value "$key.Partitions" array <<< "$listing" 2>/dev/null || true)
                [[ -z $content && ( -z $parts || $parts == 0 ) ]] || continue
                info=$(diskutil info -plist "$disk") || disk_error "could not inspect $disk"
                [[ $(plist_value DeviceIdentifier string <<< "$info") == "$disk" &&
                   $(plist_value WholeDisk bool <<< "$info") == true &&
                   $(plist_value Internal bool <<< "$info") == true ]] || disk_error "unverified whole disk $disk"
                mark=$(read_marker "$disk") || disk_error "could not read the marker sector on $disk"
                [[ ${#mark} == 1024 ]] || disk_error "short marker sector on $disk"
                if [[ $mark == "$scratch_marker" ]]; then
                    [[ -z $scratch_match ]] || disk_error 'duplicate scratch marker'
                    role=scratch gib=$scratch_gib serial=REIMS-SCRATCH scratch_match=$disk
                elif [[ $mark == "$target_marker" ]]; then
                    [[ -z $target_match ]] || disk_error 'duplicate target marker'
                    role=target gib=$target_gib serial=REIMS-TARGET target_match=$disk
                else
                    continue
                fi
                actual=$(plist_value TotalSize integer <<< "$info") || disk_error "missing $role disk capacity"
                [[ $actual == "$((gib * 1073741824))" ]] || disk_error "unexpected $role disk capacity"
                actual=$(plist_value SerialNumber string <<< "$info" 2>/dev/null ||
                         plist_value DeviceSerialNumber string <<< "$info" 2>/dev/null || true)
                [[ -z $actual || $actual == "$serial" ]] || disk_error "unexpected $role disk serial"
            done
            if [[ -z $target_match ]]; then
                last_err='target marker missing'
            elif [[ $wanted == both && ( -z $scratch_match || $scratch_match == "$target_match" ) ]]; then
                last_err='scratch marker missing or conflicts with target'
            else
                if [[ $wanted == both ]]; then
                    printf '%s %s\n' "$scratch_match" "$target_match"
                else
                    printf '%s\n' "$target_match"
                fi
                return 0
            fi
        fi
        if (( attempt < max_attempts )); then
            sleep 2
        fi
    done
    disk_error "${last_err:-target marker missing}"
}

scratch_point=/Volumes/GGScratch
scratch_uuid=''
scratch_from_uuid() {
    local info container stores
    info=$(diskutil info -plist "$scratch_uuid") || return 1
    [[ $(plist_value VolumeUUID string <<< "$info") == "$scratch_uuid" ]] || return 1
    container=$(plist_value APFSContainerReference string <<< "$info") || return 1
    stores=$(physical_stores "$container") || return 1
    [[ $stores == "$scratch" ]] || return 1
    plist_value MountPoint string <<< "$info"
}

prepare_scratch() {
    local matches info
    [[ ${#scratch_marker} == 1024 && ${#target_marker} == 1024 &&
       $scratch_marker != *[!a-f0-9]* && $target_marker != *[!a-f0-9]* &&
       $scratch_marker != "$target_marker" ]] || disk_error 'missing or conflicting session markers'
    matches=$(find_disks both 1) || exit 1
    read -r scratch target <<< "$matches"
    [[ ! -e $scratch_point && ! -L $scratch_point ]] || disk_error 'GGScratch mount point already exists'
    [[ $(find_disks both) == "$matches" ]] || disk_error 'disk identity changed before scratch formatting'
    sudo -n diskutil eraseDisk APFS GGScratch GPT "$scratch" || disk_error 'could not format the authenticated scratch disk'
    info=$(diskutil info -plist "$scratch_point") || disk_error 'GGScratch did not mount at the expected path'
    scratch_uuid=$(plist_value VolumeUUID string <<< "$info") || disk_error 'GGScratch volume UUID missing'
    [[ $scratch_uuid =~ ^[a-fA-F0-9-]{36}$ && $(scratch_from_uuid) == "$scratch_point" ]] ||
        disk_error 'GGScratch UUID or mount path does not map to the authenticated scratch disk'
    sudo -n diskutil enableOwnership "$scratch_point"
    [[ $(diskutil info -plist "$scratch_uuid" | plist_value GlobalPermissionsEnabled bool) == true ]]
    sudo -n chmod 0755 "$scratch_point"
    printf 'Golden Gate donor scratch: %s (%s), target: %s\n' "$scratch" "$scratch_uuid" "$target"
}

recheck_target() {
    [[ $(scratch_from_uuid) == "$scratch_point" && $(find_disks target) == "$target" ]] ||
        disk_error 'scratch mount or target identity changed before assembly'
}

unmount_scratch() {
    if [[ -n $scratch_uuid && $(scratch_from_uuid) == "$scratch_point" ]]; then
        sudo -n diskutil unmountDisk "$scratch"
    fi
}
