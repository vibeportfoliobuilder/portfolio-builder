"""opencode_guard_test.py - tests for .opencode/plugins/pb-secrets-guard.ts, the OpenCode secrets guard.

Run with `make test-scripts`. The plugin is copied with the scanner into a temporary project and
loaded by node the way OpenCode 2 loads it: the default export's setup gets a context, registers its
"execute.before" tool hook, and the test calls that hook. Skipped without a node that runs TypeScript.
Every secret below is an obviously fake value built at run time.
"""

import json
import os
import shutil
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(HERE)
PLUGIN = os.path.join(REPO, ".opencode", "plugins", "pb-secrets-guard.ts")

FAKE_GITHUB = "gh" + "p_" + "x" * 36
FAKE_AWS = "AK" + "IA" + "X" * 16

# Loads the plugin, prints its id and hook names, then one line per call: null or the error's text.
DRIVER = """
const { pathToFileURL } = await import("node:url")
const plugin = (await import(pathToFileURL(process.argv[2]).href)).default
const hooks = {}
await plugin.setup({ tool: { hook: async (name, fn) => { hooks[name] = fn } } })
const out = { id: plugin.id, hooks: Object.keys(hooks), results: [] }
for (const [tool, input] of JSON.parse(process.argv[3])) {
  try { await hooks["execute.before"]({ tool, input }); out.results.push(null) }
  catch (e) { out.results.push(e.message) }
}
console.log(JSON.stringify(out))
"""


def node_runs_typescript():
    node = shutil.which("node")
    if not node:
        return False
    with tempfile.TemporaryDirectory() as d:
        p = os.path.join(d, "t.ts")
        with open(p, "w") as f:
            f.write("const x: number = 1\nexport default x\n")
        return subprocess.run([node, p], capture_output=True).returncode == 0


@unittest.skipUnless(node_runs_typescript(), "no node that runs TypeScript (22.18 or later)")
class OpenCodeGuardTest(unittest.TestCase):
    def setUp(self):
        self.root = os.path.realpath(tempfile.mkdtemp(prefix="pb-opencode-test-"))
        self.addCleanup(shutil.rmtree, self.root, True)
        os.makedirs(os.path.join(self.root, ".opencode", "plugins"))
        os.makedirs(os.path.join(self.root, "scripts"))
        self.plugin = shutil.copy(PLUGIN, os.path.join(self.root, ".opencode", "plugins"))
        shutil.copy(os.path.join(HERE, "secrets-scan.py"), os.path.join(self.root, "scripts"))
        self.driver = os.path.join(self.root, "driver.mjs")
        with open(self.driver, "w") as f:
            f.write(DRIVER)

    def load(self, *calls):
        r = subprocess.run(["node", self.driver, self.plugin, json.dumps(calls)], capture_output=True, cwd=self.root)
        self.assertEqual(r.returncode, 0, r.stderr.decode())
        return json.loads(r.stdout)

    def call(self, tool, **args):
        return self.load([tool, args])["results"][0]

    def test_plugin_shape(self):
        out = self.load()
        self.assertEqual(out["id"], "pb-secrets-guard")
        self.assertEqual(out["hooks"], ["execute.before"])

    def test_a_secret_is_blocked_in_every_tool(self):
        patch = "*** Begin Patch\n*** Add File: a.md\n+k %s\n*** End Patch" % FAKE_GITHUB
        for tool, args in [("write", {"path": "a.md", "content": FAKE_GITHUB}),
                           ("edit", {"path": "a.md", "oldString": "x", "newString": FAKE_GITHUB}),
                           ("patch", {"patchText": patch}),
                           ("shell", {"command": "echo " + FAKE_GITHUB}),
                           ("bash", {"command": "echo " + FAKE_GITHUB})]:
            with self.subTest(tool):
                msg = self.call(tool, **args)
                self.assertIn("GitHub token", msg or "")
                self.assertNotIn(FAKE_GITHUB, msg)

    def test_clean_calls_removals_and_secret_homes_pass(self):
        patch = "*** Begin Patch\n*** Update File: a.md\n@@\n-k %s\n+k\n*** End Patch" % FAKE_GITHUB
        self.assertIsNone(self.call("write", path="a.md", content="hello"))
        self.assertIsNone(self.call("shell", command="./pb packs"))
        self.assertIsNone(self.call("read", path="a.md"))
        self.assertIsNone(self.call("edit", path="a.md", oldString=FAKE_GITHUB, newString="x"))
        self.assertIsNone(self.call("patch", patchText=patch))
        for home in [".env", "data/secrets/x", os.path.join(self.root, "data", "secrets", "x")]:
            self.assertIsNone(self.call("write", path=home, content=FAKE_GITHUB), home)

    def test_fails_open_without_the_scanner(self):
        os.remove(os.path.join(self.root, "scripts", "secrets-scan.py"))
        self.assertIsNone(self.call("write", path="a.md", content=FAKE_GITHUB))

    @unittest.skipUnless(shutil.which("git"), "git not installed")
    def test_git_commit_scans_the_staged_diff(self):
        subprocess.run(["git", "init", "-q"], cwd=self.root, check=True)
        with open(os.path.join(self.root, "cfg.txt"), "w") as f:
            f.write("key " + FAKE_AWS + "\n")
        subprocess.run(["git", "add", "cfg.txt"], cwd=self.root, check=True)
        self.assertIn("AWS access key id at cfg.txt:1", self.call("shell", command="git commit -m x") or "")


if __name__ == "__main__":
    unittest.main()
