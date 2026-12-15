import importlib.util
import pathlib
import urllib.request

import pytest

# Load the launcher by path. Importing the sop package needs the native library.
_spec = importlib.util.spec_from_file_location(
    "sop_httpserver", pathlib.Path(__file__).resolve().parents[1] / "sop" / "httpserver.py"
)
_mod = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_mod)
ReleaseRedirect = _mod.ReleaseRedirect


def _redirect(url):
    req = urllib.request.Request("https://github.com/x/y/releases/download/v1/server")
    return ReleaseRedirect().redirect_request(req, None, 302, "Found", {}, url)


@pytest.mark.parametrize("url", [
    "https://github.com/x/y/releases/download/v1/server",
    "https://objects.githubusercontent.com/a/b",
    "https://release-assets.githubusercontent.com/a/b",
    "https://GitHub.com/x/y",
])
def test_release_hosts_are_followed(url):
    assert _redirect(url) is not None


@pytest.mark.parametrize("url", [
    "https://evilgithub.com/x",
    "https://github.com.evil.example/x",
    "https://evil.example/github.com",
    "http://github.com/x",
    "https:///no-host",
])
def test_other_hosts_are_refused(url):
    with pytest.raises(ValueError):
        _redirect(url)
