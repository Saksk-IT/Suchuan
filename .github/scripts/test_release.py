import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import release


class ReleaseTests(unittest.TestCase):
    def test_version(self):
        for bad in ("v1.2.3", "1.2.3-rc.0", "01.2.3", "0.1.65536", "1.2.3\n", "a/b"):
            self.assertIsNone(release.version_number(bad))
        self.assertGreater(release.version_number("0.1.10"), release.version_number("0.1.9"))

    def test_target(self):
        sha = "a" * 40
        version = Path("internal/update/VERSION").read_text().strip()
        env = dict(GITHUB_REPOSITORY=release.REPO, GITHUB_REF="refs/heads/main",
                   GITHUB_EVENT_NAME="workflow_dispatch", GITHUB_SHA=sha, VERSION_INPUT=version,
                   GITHUB_ACTOR="Saksk-IT", GITHUB_TRIGGERING_ACTOR="Saksk-IT", PUBLISH="true")
        for key, value in (("GITHUB_REF", "refs/tags/main"), ("GITHUB_ACTOR", "other"),
                           ("GITHUB_TRIGGERING_ACTOR", "other"), ("GITHUB_EVENT_NAME", "push"),
                           ("EXPECTED_SHA", "f" * 40), ("VERSION_INPUT", "other")):
            with self.assertRaises(SystemExit):
                release.validate_target({**env, key: value})
        main = {"sha": sha}
        run = {"workflow_runs": [{"head_sha": sha, "conclusion": "success"}]}
        with patch("release.api", side_effect=[main, {"workflow_runs": []}]), self.assertRaises(SystemExit):
            release.validate_target(env)
        with patch("release.api", side_effect=[main, run, []]), patch("release.gh", return_value="v"+version):
            with self.assertRaises(SystemExit):
                release.validate_target(env)
        with patch("release.api", side_effect=[main, run, []]), patch("release.gh", return_value="v0.0.0"):
            self.assertEqual(release.validate_target(env)[0], "v"+version)

    def test_digests(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            for name in release.ASSETS:
                (folder / name).write_bytes(b"x")
            digest = release.hashlib.sha256(b"x").hexdigest()
            (folder / release.SUMS).write_text("".join(f"{digest}  {n}\n" for n in release.ASSETS))
            digests = release.check_files(folder)
            assets = [{"name": n, "digest": "sha256:" + d, "state": "uploaded"} for n, d in digests.items()]
            release.check_assets({"assets": assets}, digests)
            assets[0]["digest"] = "sha256:invalid"
            with self.assertRaises(SystemExit):
                release.check_assets({"assets": assets}, digests)
            (folder / release.ASSETS[0]).write_bytes(b"changed")
            with self.assertRaises(SystemExit):
                release.check_files(folder)


if __name__ == "__main__":
    unittest.main()
