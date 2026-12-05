import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const repository = fileURLToPath(new URL("../", import.meta.url));
const npmCli = process.env.npm_execpath;

function run(command, args, { capture = false, env = {} } = {}) {
    const result = spawnSync(command, args, {
        cwd: repository,
        env: { ...process.env, ...env },
        encoding: "utf8",
        stdio: capture ? ["ignore", "pipe", "inherit"] : "inherit"
    });

    if (result.error) throw result.error;
    if (result.status !== 0) {
        throw new Error(`${command} ${args.join(" ")} 失败（${result.signal ?? result.status}）`);
    }

    return result.stdout?.trim();
}

function npm(...args) {
    run(process.execPath, [npmCli, "--prefix", "web", ...args]);
}

function verifyBuilds() {
    const revision = run("git", ["rev-parse", "HEAD"], { capture: true });
    const modified = Boolean(run("git", ["status", "--porcelain"], { capture: true }));
    const directory = mkdtempSync(join(tmpdir(), "egress-gateway-verify-"));
    const platforms = [
        { GOOS: "windows", GOARCH: "amd64", filename: "gateway.exe" },
        { GOOS: "linux", GOARCH: "amd64", filename: "gateway-linux-amd64" },
        { GOOS: "darwin", GOARCH: "arm64", filename: "gateway-darwin-arm64" }
    ];

    try {
        for (const { GOOS, GOARCH, filename } of platforms) {
            console.log(`\n验证 ${GOOS}/${GOARCH} 构建`);
            const binary = join(directory, filename);
            run("go", [
                "build", "-mod=readonly", "-buildvcs=true", "-trimpath", "-ldflags=-s -w",
                "-o", binary, "./cmd/gateway"
            ], { env: { GOOS, GOARCH, CGO_ENABLED: "0" } });

            const metadata = run("go", ["version", "-m", binary], { capture: true }).split(/\r?\n/);
            if (!metadata.includes(`\tbuild\tvcs.revision=${revision}`) ||
                !metadata.includes(`\tbuild\tvcs.modified=${modified}`)) {
                throw new Error(`${filename} 的构建来源与当前工作树不一致`);
            }
        }
    } finally {
        rmSync(directory, { recursive: true, force: true });
    }
}

if (!npmCli) throw new Error("请运行 npm --prefix web run verify");

console.log("验证 Go 测试与静态检查");
run("go", ["test", "-mod=readonly", "-count=1", "./..."]);
run("go", ["vet", "-mod=readonly", "./..."]);
if (process.platform === "linux") {
    console.log("\n验证 Go 竞态检测");
    run("go", ["test", "-mod=readonly", "-race", "-count=1", "./..."]);
}

console.log("\n验证前端生产构建与依赖");
npm("ci", "--no-audit");
npm("run", "build");
npm("audit", "--audit-level", "high");

console.log("\n扫描 Go 依赖");
run("go", ["run", "golang.org/x/vuln/cmd/govulncheck@v1.10.0", "./..."]);

verifyBuilds();
console.log("\n本地验证通过");
