import runpy
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, call, patch


App = runpy.run_path(str(Path(__file__).resolve().parents[1] / "scripts" / "wirelens"))["App"]
dashboard = App.main.__globals__


def snapshot(*active, cable=True):
    links = {name: ("UP", None) for name, _ in dashboard["INTERFACES"]}
    if not cable:
        links[dashboard["EXTERNAL"]] = ("NO CABLE", None)
    return {
        "services": {key: ("on" if key in active else "off", "")
                     for key, _, _ in dashboard["SWITCHES"].values()},
        "links": links, "rates": {name: (0, 0) for name in links},
        "bridge": ("on", "protected"), "uptime": 0, "disk": None,
        "captures": [], "archived": [],
    }


class EnableAllTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.must = Mock(return_value="")
        self.enterContext(patch.dict(
            dashboard, must=self.must, current_mirrors=lambda: {},
            SYSCTL_FILE=str(Path(folder.name) / "sysctl.conf"),
            DROPIN=str(Path(folder.name) / "external-mirror.conf"),
        ))
        self.app = App.__new__(App)
        self.app.interval = 5
        self.app.collector = Mock()
        self.app.draw = Mock()
        self.on = snapshot("record", "mon0", "port", "clean")

    def press(self, keys, before, after=None):
        self.app.key = Mock(side_effect=keys)
        self.app.collector.collect.side_effect = [before, before, after]
        self.app.main()
        return self.app.draw.call_args.args[1:]

    def test_enable_both_mirrors_and_units(self):
        _, color = self.press("Ayq", snapshot(), self.on)
        self.assertEqual(color, dashboard["GREEN"])
        commands = [c.args for c in self.must.call_args_list]
        mirrors = [cmd for cmd in commands if cmd[0] == "ovs-vsctl"]
        self.assertEqual(len(mirrors), 2)
        for cmd, name in zip(mirrors, ("mirror-local", "mirror-external")):
            self.assertIn("name=" + name, cmd)
            self.assertIn("select-src-port=@p2,@p3", cmd)
        for unit in ("CAPTURE_UNIT", "PRUNE_TIMER"):
            self.assertIn(("systemctl", "enable", "--now", dashboard[unit]), commands)

    def test_cancel_and_repeat_do_not_change_anything(self):
        self.press("Anq", snapshot())
        self.press("AYq", self.on, self.on)
        self.must.assert_not_called()

    def test_restore_local_mirror_without_restarting_recording(self):
        self.press("Ayq", snapshot("record", "port", "clean"), self.on)
        self.assertIn("name=mirror-local", self.must.call_args_list[0].args)
        self.assertEqual(self.must.call_args_list[1:], [call("ip", "link", "set", "mon0", "up")])

    def test_busy_port_preserves_recording_and_enables_cleanup(self):
        self.must.side_effect = lambda *cmd: "in use" if cmd[:2] == ("ip", "-4") else ""
        msg, color = self.press("Ayq", snapshot("record", "mon0"), snapshot("record", "mon0", "clean"))
        self.assertIn("already in use", msg)
        self.assertEqual(color, dashboard["RED"])
        self.must.assert_called_with("systemctl", "enable", "--now", dashboard["PRUNE_TIMER"])
        self.assertEqual(self.must.call_count, 2)

    def test_no_cable_or_inactive_service_is_not_success(self):
        self.assertEqual(self.press("Ayq", self.on, snapshot())[1], dashboard["RED"])
        unplugged = snapshot("record", "mon0", "port", "clean", cable=False)
        self.assertEqual(self.press("Ayq", self.on, unplugged)[1], dashboard["YELLOW"])
        self.assertEqual(dashboard["summary"](unplugged)[1], dashboard["YELLOW"])

    def test_lowercase_still_archives(self):
        self.app.archive = Mock(return_value=("Archived", None))
        self.press("aq", self.on)
        self.app.archive.assert_called_once_with(self.on)
        self.must.assert_not_called()
