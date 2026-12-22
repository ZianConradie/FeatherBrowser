"""Build and verify a native qualification archive without publishing a release."""
import hashlib
import json
import os
from pathlib import Path
import platform
import subprocess
import tempfile
import zipfile

root = Path(__file__).resolve().parents[1]
dist = root / "dist"
dist.mkdir(exist_ok=True)
goos, arch = subprocess.check_output(
    ["go", "env", "GOOS", "GOARCH"], cwd=root, text=True
).splitlines()
exe = "featherbrowser.exe" if goos == "windows" else "featherbrowser"
name = f"featherbrowser-qualification-{goos}-{arch}"
archive = dist / f"{name}.zip"
with tempfile.TemporaryDirectory() as tmp:
    binary = Path(tmp) / exe
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-o", str(binary),
                    "./cmd/featherbrowser"], cwd=root, check=True)
    metadata = {
        "goos": goos, "goarch": arch,
        "go_version": subprocess.check_output(["go", "version"], text=True).strip(),
        "commit": subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=root, text=True).strip(),
        "working_tree_dirty": bool(subprocess.check_output(["git", "status", "--porcelain", "--untracked-files=no"], cwd=root, text=True).strip()),
        "binary_sha256": hashlib.sha256(binary.read_bytes()).hexdigest(),
    }
    with zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_DEFLATED) as z:
        z.write(binary, exe)
        for file in [root / "LICENSE", root / "THIRD_PARTY_NOTICES.md",
                     *sorted((root / "licenses").glob("*"))]:
            if file.is_file():
                z.write(file, file.relative_to(root).as_posix())
        z.writestr("qualification.json", json.dumps(metadata, indent=2))
    with zipfile.ZipFile(archive) as z:
        if z.testzip() is not None:
            raise RuntimeError("Archive CRC check failed")
        extracted = Path(tmp) / "verify"
        extracted.mkdir()
        z.extractall(extracted)
    restored = extracted / exe
    if hashlib.sha256(restored.read_bytes()).hexdigest() != metadata["binary_sha256"]:
        raise RuntimeError("Binary digest mismatch")
    if os.name != "nt":
        restored.chmod(0o755)
    for args in (["version", "--json"], ["doctor", "--offline", "--json"], ["help", "--json"]):
        result = subprocess.check_output([str(restored), *args], text=True)
        json.loads(result)
digest = hashlib.sha256(archive.read_bytes()).hexdigest()
archive.with_suffix(".zip.sha256").write_text(f"{digest}  {archive.name}\n")
print(f"Verified {archive.name} sha256={digest} platform={platform.platform()}")
