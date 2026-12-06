"""Apply the optional GUI encrypted-session extension; fail on upstream drift."""
from pathlib import Path
import shutil
import sys


def replace_once(text, old, new):
    if text.count(old) != 1:
        raise ValueError(f"Upstream integration point changed: {old[:100]!r}")
    return text.replace(old, new, 1)


def apply(root, overlay=None):
    root = Path(root)
    overlay = Path(overlay) if overlay else Path(__file__).resolve().parents[1] / "patches/gui-session"
    common = (root / "cmd/common.go").read_text()
    common = replace_once(common, 'func initWithCommand(cmd *cobra.Command) {',
                          'func initWithCommand(cmd *cobra.Command) error {')
    common = replace_once(common,
        '	stateDirectory := util.Must(prepareStateDirectory(dependencies.OS, dependencies.Machine.HomeDirectory()))\n'
        '	dependencies.CookieJar = newCookieJar(stateDirectory)\n'
        '	dependencies.Keychain = newKeychain(stateDirectory, interactive)',
        '	if guiEncryptedSessionV1 {\n'
        '		if err := initGUIEncryptedSession(cmd.Name() == "get-version-metadata-pool"); err != nil { return err }\n'
        '	} else {\n'
        '		if guiStateDirectory != "" { return errors.New("--gui-state-dir requires --gui-encrypted-session-v1") }\n'
        '		stateDirectory := util.Must(prepareStateDirectory(dependencies.OS, dependencies.Machine.HomeDirectory()))\n'
        '		dependencies.CookieJar = newCookieJar(stateDirectory)\n'
        '		dependencies.Keychain = newKeychain(stateDirectory, interactive)\n'
        '	}')
    common = replace_once(common, '		Machine:         dependencies.Machine,\n	})\n}',
                          '		Machine:         dependencies.Machine,\n	})\n	return nil\n}')
    root_cmd = (root / "cmd/root.go").read_text()
    root_cmd = replace_once(root_cmd,
        'PersistentPreRun: func(cmd *cobra.Command, args []string) {',
        'PersistentPreRunE: func(cmd *cobra.Command, args []string) error {')
    root_cmd = replace_once(root_cmd, '			cmd.SetContext(ctx)\n			initWithCommand(cmd)',
                            '			cmd.SetContext(ctx)\n			return initWithCommand(cmd)')
    root_cmd = replace_once(root_cmd, '	cmd.AddCommand(authCmd())',
        '	cmd.PersistentFlags().BoolVar(&guiEncryptedSessionV1, "gui-encrypted-session-v1", false, "use encrypted credentials and cookies; read a 32-byte base64url key from stdin")\n'
        '	cmd.PersistentFlags().StringVar(&guiStateDirectory, "gui-state-dir", "", "explicit isolated directory for the encrypted GUI session (no legacy migration)")\n\n'
        '	cmd.AddCommand(authCmd())')
    root_cmd = replace_once(root_cmd, '\tcmd.AddCommand(getVersionMetadataCmd())',
                            '\tcmd.AddCommand(getVersionMetadataCmd())\n\tcmd.AddCommand(getVersionMetadataBatchCmd())\n\tcmd.AddCommand(getVersionMetadataPoolCmd())')
    # A pre-run failure must never retry opening the default OS credential store.
    root_cmd = replace_once(root_cmd, '			initWithCommand(cmd)',
                            '			dependencies.Logger = newLogger(OutputFormatJSON, false)')
    added_paths = [str(source.relative_to(overlay)) for source in overlay.rglob("*.go")]
    for relative in [*added_paths, "internal/guisession"]:
        if (root / relative).exists():
            raise ValueError(f"Refusing to overwrite existing upstream path: {relative}")
    (root / "cmd/common.go").write_text(common)
    (root / "cmd/root.go").write_text(root_cmd)
    for source in overlay.rglob("*.go"):
        target = root / source.relative_to(overlay)
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source, target)


if __name__ == "__main__":
    apply(sys.argv[1])
