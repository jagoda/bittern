package config

// migrateDocument applies every adjacent migration needed to reach the current
// schema version. It is a pure function: it never mutates its input and never
// reads configuration, hardware, or any other external state.
func migrateDocument(document any) any {
	root, ok := document.(map[string]any)
	if !ok {
		return document
	}
	version, ok := root["schema_version"].(int)
	if !ok {
		return document
	}
	switch version {
	case 1:
		return migrateV6ToV7(migrateV5ToV6(migrateV4ToV5(migrateV3ToV4(migrateV2ToV3(migrateV1ToV2(root))))))
	case 2:
		return migrateV6ToV7(migrateV5ToV6(migrateV4ToV5(migrateV3ToV4(migrateV2ToV3(root)))))
	case 3:
		return migrateV6ToV7(migrateV5ToV6(migrateV4ToV5(migrateV3ToV4(root))))
	case 4:
		return migrateV6ToV7(migrateV5ToV6(migrateV4ToV5(root)))
	case 5:
		return migrateV6ToV7(migrateV5ToV6(root))
	case 6:
		return migrateV6ToV7(root)
	default:
		return document
	}
}

// migrateV1ToV2 changes only the version and the storage recording shape.
// A version 1 device_role becomes one drive selector. A version 1 mount_point
// stays a mount point and gets an empty member list because it does not name a
// physical member. An empty drives list is the version 2 unconfigured state.
func migrateV1ToV2(document map[string]any) map[string]any {
	result := cloneDocument(document).(map[string]any)
	result["schema_version"] = 2

	storage, ok := result["storage"].(map[string]any)
	if !ok {
		return result
	}
	recording, ok := storage["recording"].(map[string]any)
	if !ok {
		return result
	}

	drives := []any{}
	if role, present := recording["device_role"]; present {
		drives = append(drives, map[string]any{"device_role": cloneDocument(role)})
		delete(recording, "device_role")
	}
	recording["drives"] = drives
	return result
}

// migrateV2ToV3 changes only the version. A version 2 camera has no profiles
// key, so the version 3 document has none either and the migrated state is the
// single-stream degradation from ADR 0037. The function never invents a profile
// and never reads outside its input.
func migrateV2ToV3(document map[string]any) map[string]any {
	result := cloneDocument(document).(map[string]any)
	result["schema_version"] = 3
	return result
}

// migrateV3ToV4 adds the owner configuration plane with its product defaults:
// continuous recording with a five second capture window, automatic camera
// management, and person detection. Everything the version 3 document already
// set, including retention and the time zone, is preserved unchanged.
func migrateV3ToV4(document map[string]any) map[string]any {
	result := cloneDocument(document).(map[string]any)
	result["schema_version"] = 4
	result["recording"] = map[string]any{
		"mode":                 "continuous",
		"pre_capture_seconds":  5,
		"post_capture_seconds": 5,
	}
	result["camera_management"] = map[string]any{
		"automatic": true,
	}
	result["detection"] = map[string]any{
		"enabled": true,
		"objects": []any{"person"},
	}
	return result
}

// migrateV4ToV5 adds the kiosk policy with the provisional 15 minute idle
// timeout default. Everything the version 4 document already set is preserved
// unchanged.
func migrateV4ToV5(document map[string]any) map[string]any {
	result := cloneDocument(document).(map[string]any)
	result["schema_version"] = 5
	result["kiosk"] = map[string]any{
		"idle_timeout": DefaultKioskIdleTimeoutText,
	}
	return result
}

// migrateV5ToV6 adds the opt-in remote-access block disabled by default.
// Every value the version 5 document already set, including the kiosk idle
// timeout, is preserved unchanged.
func migrateV5ToV6(document map[string]any) map[string]any {
	result := cloneDocument(document).(map[string]any)
	result["schema_version"] = 6
	result["remote_access"] = map[string]any{
		"wireguard": map[string]any{
			"enabled": false,
		},
		"ssh": map[string]any{
			"enabled":         false,
			"authorized_keys": []any{},
		},
	}
	return result
}

// migrateV6ToV7 adds the kiosk enabled flag defaulting to true so existing
// devices keep the current local kiosk behaviour. Every value the version 6
// document already set, including the kiosk idle timeout, is preserved
// unchanged.
func migrateV6ToV7(document map[string]any) map[string]any {
	result := cloneDocument(document).(map[string]any)
	result["schema_version"] = 7
	kiosk, ok := result["kiosk"].(map[string]any)
	if !ok {
		return result
	}
	if _, present := kiosk["enabled"]; !present {
		kiosk["enabled"] = true
	}
	return result
}

func cloneDocument(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			result[key] = cloneDocument(item)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = cloneDocument(item)
		}
		return result
	default:
		return value
	}
}
