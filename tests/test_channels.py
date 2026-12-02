import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'scripts'))
from channels import CHANNELS, GUI_PATCH, archive_stem, is_patched
from check_updates import build_decision, published_manifest, recipe_digest
from package import TARGETS, create_package
from manifest import create_manifest, release_notes
import resolve

SHA = 'a' * 40
RECIPE = 'c' * 64
REPO = 'example/ipatool-nightly'


def identity(channel):
    return {
        'schema_version': 1, 'channel': channel,
        'version': f'2.8.1-{channel}.20261202.1.1+{SHA[:12]}',
        'upstream_repository': 'majd/ipatool',
        'upstream_ref': 'v2.8.1' if channel == 'stable-patch' else 'main',
        'upstream_commit': SHA, 'upstream_url': f'https://github.com/majd/ipatool/commit/{SHA}',
        'build_repository': REPO, 'build_recipe_sha256': RECIPE,
        'source_patches': [GUI_PATCH] if is_patched(channel) else [],
        'gui_session_protocol': int(is_patched(channel)),
        'workflow_run_id': '123', 'workflow_run_url': f'https://github.com/{REPO}/actions/runs/123',
        'source_date_epoch': 1794958982,
    }


class ChannelTests(unittest.TestCase):
    def test_independent_baselines_skip_unchanged_and_reject_other_channels(self):
        for channel in CHANNELS:
            previous = identity(channel)
            with self.subTest(channel=channel), patch('check_updates.api', return_value={'status':'completed', 'conclusion':'success'}):
                self.assertFalse(build_decision(SHA, RECIPE, previous, REPO, channel, previous['upstream_ref'])[0])
                foreign = {**previous, 'channel': next(c for c in CHANNELS if c != channel)}
                with self.assertRaises(ValueError):
                    build_decision(SHA, RECIPE, foreign, REPO, channel, previous['upstream_ref'])

    def test_ordinary_nightly_rebuilds_if_previous_manifest_contains_patch(self):
        previous = {**identity('nightly'), 'source_patches': [GUI_PATCH], 'gui_session_protocol': 1}
        self.assertTrue(build_decision(SHA, RECIPE, previous, REPO)[0])

    def test_new_stable_tag_rebuilds_even_if_it_points_to_same_commit(self):
        self.assertTrue(build_decision(SHA, RECIPE, identity('stable-patch'), REPO, 'stable-patch', 'v2.8.2')[0])

    def test_stable_uses_non_prerelease_and_its_exact_tag_commit(self):
        with tempfile.TemporaryDirectory() as temp:
            previous = Path.cwd()
            os.chdir(temp)
            try:
                env = {'BUILD_CHANNEL':'stable-patch', 'FORCE_REBUILD':'true', 'GITHUB_EVENT_NAME':'workflow_dispatch',
                       'GITHUB_REPOSITORY':REPO, 'GITHUB_RUN_ID':'123', 'GITHUB_RUN_NUMBER':'1',
                       'GITHUB_RUN_ATTEMPT':'1', 'GITHUB_SHA':'d'*40, 'GITHUB_OUTPUT':str(Path(temp)/'output')}
                with patch.dict(os.environ, env), patch('resolve.recipe_digest', return_value=RECIPE), patch('resolve.api', side_effect=[
                    {'tag_name':'v2.8.1', 'prerelease':False, 'draft':False},
                    {'sha':SHA, 'commit':{'committer':{'date':'2026-11-11T00:00:00Z'}}},
                ]) as request:
                    resolve.main()
                self.assertEqual(request.call_args.args, ('repos/majd/ipatool/commits/tags/v2.8.1',))
                metadata = json.loads(Path('metadata/build.json').read_text())
                self.assertEqual(metadata['channel'], 'stable-patch')
                self.assertEqual(metadata['upstream_ref'], 'v2.8.1')
                self.assertEqual(metadata['source_patches'], [GUI_PATCH])
                self.assertEqual(metadata['gui_session_protocol'], 1)
            finally:
                os.chdir(previous)
        for release in ({'tag_name':'v2.8.1', 'prerelease':True}, {'tag_name':'main'}, {'tag_name':'v2.8.1', 'draft':True}):
            with self.subTest(release=release), patch('resolve.api', return_value=release), self.assertRaises(ValueError):
                resolve.stable_release()

    def test_every_workflow_file_affects_recipe(self):
        with tempfile.TemporaryDirectory() as temp:
            root=Path(temp)
            workflows=root/'.github/workflows'
            workflows.mkdir(parents=True)
            (workflows/'nightly.yml').write_text('one')
            before=recipe_digest(root)
            (workflows/'build-channel.yml').write_text('two')
            self.assertNotEqual(before, recipe_digest(root))

    def test_release_state_matches_channel(self):
        for channel in CHANNELS:
            with patch('check_updates.api', return_value={'draft':False, 'prerelease':channel != 'stable-patch', 'assets':[]}) as request:
                self.assertIsNone(published_manifest(REPO, channel))
                request.assert_called_once_with(f'repos/{REPO}/releases/tags/{channel}', allow_missing=True)

    def test_all_channels_have_distinct_packages_metadata_links_and_disclosures(self):
        with tempfile.TemporaryDirectory() as temp:
            root=Path(temp)
            (root/'binary').write_bytes(b'synthetic binary')
            (root/'LICENSE').write_text('upstream license')
            for channel in CHANNELS:
                metadata=root/'metadata.json'
                metadata.write_text(json.dumps(identity(channel)))
                dist=root/channel
                for target in TARGETS:
                    create_package(root/'binary', root/'LICENSE', metadata, target, 'go test', dist)
                manifest=create_manifest(dist, metadata)
                notes=release_notes(manifest)
                for asset in manifest['assets']:
                    self.assertIn(f'/releases/download/{channel}/', asset['url'])
                    self.assertEqual(asset['asset'], archive_stem(channel, asset['target'])+'.tar.gz')
                if channel == 'nightly':
                    self.assertIn('No local source patches', notes)
                    self.assertEqual(manifest['source_patches'], [])
                else:
                    self.assertIn('including the Apple password', notes)
                    self.assertIn('losing the key', notes)
                    self.assertIn(f'/ipatool-{channel}-macos-amd64.zip', notes)
