/**
 * Post-install script: downloads pre-built pgq binary from GitHub releases.
 * Falls back to building from source if Go is available.
 */
const { execSync } = require("child_process");
const fs = require("fs");
const path = require("path");
const https = require("https");

const REPO = "Complead/pgq";
const BIN_DIR = path.join(require("os").homedir(), ".pgq", "bin");
const VERSION_FILE = path.join(BIN_DIR, ".version");

function getPlatformArch() {
  const platform = process.platform; // win32, linux, darwin
  const arch = process.arch; // x64, arm64
  const os = platform === "win32" ? "windows" : platform;
  const cpu = arch === "x64" ? "amd64" : arch;
  const ext = platform === "win32" ? ".exe" : "";
  return { os, cpu, ext };
}

function getPackageVersion() {
  const pkg = JSON.parse(fs.readFileSync(path.join(__dirname, "..", "package.json"), "utf8"));
  return pkg.version;
}

function download(url, dest) {
  return new Promise((resolve, reject) => {
    const follow = (url) => {
      https.get(url, (res) => {
        if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
          follow(res.headers.location);
          return;
        }
        if (res.statusCode !== 200) {
          reject(new Error(`Download failed: ${res.statusCode} from ${url}`));
          return;
        }
        const file = fs.createWriteStream(dest);
        res.pipe(file);
        file.on("finish", () => { file.close(); resolve(); });
      }).on("error", reject);
    };
    follow(url);
  });
}

async function tryDownload() {
  const { os, cpu, ext } = getPlatformArch();
  const version = getPackageVersion();
  const filename = `pgq-${os}-${cpu}${ext}`;
  const url = `https://github.com/${REPO}/releases/download/v${version}/${filename}`;
  const dest = path.join(BIN_DIR, `pgq${ext}`);

  fs.mkdirSync(BIN_DIR, { recursive: true });

  console.log(`Downloading pgq v${version} for ${os}/${cpu}...`);
  await download(url, dest);

  if (process.platform !== "win32") {
    fs.chmodSync(dest, 0o755);
  }

  fs.writeFileSync(VERSION_FILE, version);
  console.log(`Installed pgq to ${dest}`);
}

function tryBuildFromSource() {
  const { ext } = getPlatformArch();
  const dest = path.join(BIN_DIR, `pgq${ext}`);
  const srcDir = path.join(__dirname, "..");

  console.log("Binary download failed, trying to build from source...");
  fs.mkdirSync(BIN_DIR, { recursive: true });
  execSync(`go build -o "${dest}" .`, { cwd: srcDir, stdio: "inherit" });

  if (process.platform !== "win32") {
    fs.chmodSync(dest, 0o755);
  }

  const version = getPackageVersion();
  fs.writeFileSync(VERSION_FILE, version);
  console.log(`Built and installed pgq to ${dest}`);
}

async function main() {
  try {
    await tryDownload();
  } catch (e) {
    console.warn(`Download failed: ${e.message}`);
    try {
      tryBuildFromSource();
    } catch (buildErr) {
      console.error(`Build from source also failed: ${buildErr.message}`);
      console.error("Please install Go (https://go.dev) and re-run, or download the binary manually.");
      process.exit(1);
    }
  }
}

main();
