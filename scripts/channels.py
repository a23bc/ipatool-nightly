"""Public channels: ordinary nightly intentionally has no local patches."""

CHANNELS = ("nightly", "nightly-patch", "stable-patch")
GUI_PATCH = "gui-encrypted-session-v1"


def validate_channel(channel):
    if channel not in CHANNELS:
        raise ValueError(f"Unknown build channel: {channel}")
    return channel


def is_patched(channel):
    return validate_channel(channel) != "nightly"


def artifact_name(channel, target):
    validate_channel(channel)
    return f"ipatool-{target}" if channel == "nightly" else f"ipatool-{channel}-{target}"


def archive_stem(channel, target):
    return f"ipatool-{validate_channel(channel)}-{target}"
