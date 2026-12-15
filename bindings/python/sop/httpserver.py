import os
import sys
import platform
import urllib.request
import subprocess
import shutil
import tempfile
from urllib.parse import urlsplit
from pathlib import Path

# Try to import version from the package, fallback to latest if running standalone
try:
    from . import __version__
except ImportError:
    __version__ = "latest"

GITHUB_REPO = "sharedcode/sop"
BINARY_NAME = "sop-httpserver"

def get_platform_info():
    system = platform.system().lower()
    machine = platform.machine().lower()
    
    if system == "darwin":
        os_name = "darwin"
    elif system == "linux":
        os_name = "linux"
    elif system == "windows":
        os_name = "windows"
    else:
        raise RuntimeError(f"Unsupported operating system: {system}")

    if machine in ["x86_64", "amd64"]:
        arch = "amd64"
    elif machine in ["arm64", "aarch64"]:
        arch = "arm64"
    else:
        raise RuntimeError(f"Unsupported architecture: {machine}")
        
    return os_name, arch

def get_binary_path():
    home = Path.home()
    sop_dir = home / ".sop" / "bin"
    sop_dir.mkdir(parents=True, exist_ok=True)
    
    ext = ".exe" if platform.system() == "Windows" else ""
    return sop_dir / (BINARY_NAME + ext)

class ReleaseRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        target = urlsplit(newurl)
        if target.scheme != "https" or target.hostname not in {
            "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"
        }:
            raise ValueError("unexpected GitHub release redirect")
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def download_binary(os_name, arch, target_path):
    # Use the package version to find the matching release
    # If version is 'latest', use the latest endpoint
    if __version__ == "latest":
        base_url = f"https://github.com/{GITHUB_REPO}/releases/latest/download"
    else:
        # Use the standard release tag format for the Unified Release (e.g. v2.2.4)
        tag = f"v{__version__}"
        base_url = f"https://github.com/{GITHUB_REPO}/releases/download/{tag}"

    filename = f"{BINARY_NAME}-{os_name}-{arch}"
    if os_name == "windows":
        filename += ".exe"
        
    url = f"{base_url}/{filename}"
    
    print(f"Downloading SOP Data Browser ({__version__}) from {url}...")
    opener = urllib.request.build_opener(ReleaseRedirect())
    try:
        with tempfile.TemporaryDirectory(dir=target_path.parent) as directory:
            staged = Path(directory) / "server"
            with opener.open(url, timeout=60) as response, staged.open("xb") as out:
                shutil.copyfileobj(response, out)
            staged.chmod(0o700)
            staged.replace(target_path)
        print("Download complete.")

        # On macOS, remove the quarantine attribute if one is set, as before.
        if sys.platform == "darwin":
            try:
                subprocess.run(["xattr", "-d", "com.apple.quarantine", str(target_path)],
                               check=False, capture_output=True)
            except OSError:
                pass  # xattr missing: the download itself succeeded.
    except Exception as e:
        sys.exit(f"Error downloading binary: {e}")

def check_version(binary_path):
    # Always return true if dev mode
    if os.environ.get("SOP_LOCAL_DEV"):
        return True

    if __version__ == "latest":
        return True
        
    try:
        # Run binary with --version
        result = subprocess.run([str(binary_path), "--version"], capture_output=True, text=True)
        if result.returncode != 0:
            return False
            
        # Output format: "SOP Data Browser v2.0.32"
        output = result.stdout.strip()
        if f"v{__version__}" in output:
            return True
            
        print(f"Version mismatch: Found {output}, expected v{__version__}")
        return False
    except Exception:
        return False

def main():
    try:
        # Check if we should run the local binary (dev mode)
        # If 'SOP_LOCAL_DEV' is set, we try to run the go binary from source or tools/httpserver
        if os.environ.get("SOP_LOCAL_DEV"):
            print("Running in LOCAL DEV mode...")
            # Attempt to run go run from the tools directory
            project_root = Path(__file__).parent.parent.parent.parent.parent # adjust as needed
            tools_dir = project_root / "tools" / "httpserver"
            # Hard to guess the path. Let's just assume the user handles it or we use the local compiled binary if provided.
            # actually, if the user invoked this script, they probably want the managed experience.
            # But if they want to test THEIR changes, they should set the version to "dev" or "latest" to skip checks?
            pass


        os_name, arch = get_platform_info()
        binary_path = get_binary_path()
        
        if not binary_path.exists() or not check_version(binary_path):
            if binary_path.exists():
                print("Updating SOP Data Browser...")
                try:
                    binary_path.unlink()
                except Exception:
                    pass # Ignore if we can't delete, download might overwrite or fail
            else:
                print(f"SOP Data Browser not found at {binary_path}")
            
            download_binary(os_name, arch, binary_path)
            
        print(f"Starting SOP Data Browser...")
        
        # Pass through any arguments
        args = [str(binary_path)] + sys.argv[1:]
        
        # Replace current process with the binary
        if platform.system() == "Windows":
            subprocess.run(args)
        else:
            os.execv(str(binary_path), args)
            
    except Exception as e:
        print(f"Error: {e}")
        sys.exit(1)

if __name__ == "__main__":
    main()
