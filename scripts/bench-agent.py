#!/usr/bin/env python3
"""Compare a fresh CLI with a warm MCP process. Python 3, standard library only."""

import argparse
import base64
import json
import math
import subprocess
from pathlib import Path
from statistics import median
from time import perf_counter_ns


def rpc(process, method, params, request_id):
    request = {"jsonrpc": "2.0", "method": method, "params": params}
    if request_id is not None:
        request["id"] = request_id
    process.stdin.write(json.dumps(request).encode() + b"\n")
    process.stdin.flush()
    if request_id is None:
        return
    while line := process.stdout.readline():
        reply = json.loads(line)
        if "id" not in reply:
            continue  # notification
        if reply["id"] != request_id or "error" in reply:
            raise RuntimeError(reply)
        return reply["result"], len(line)
    raise RuntimeError("MCP server closed stdout")


def percentiles(samples):
    return f"{median(samples)/1e6:.3f}/{sorted(samples)[math.ceil(len(samples)*.95)-1]/1e6:.3f}"


def measure(args, name, source, invalid=False):
    cli, call, fetch, total, responses = [], [], [], [], []
    with subprocess.Popen([args.server], stdin=subprocess.PIPE, stdout=subprocess.PIPE) as server:
        rpc(server, "initialize", {"protocolVersion": "2025-11-25", "capabilities": {},
             "clientInfo": {"name": "tgw-bench", "version": "1"}}, 0)
        rpc(server, "notifications/initialized", {}, None)
        params = {"name": "tgw_render", "arguments": {"source": source}}
        for i in range(args.samples + 1):
            start = perf_counter_ns()
            run = subprocess.run([args.cli, "-"], input=source.encode(), capture_output=True, timeout=10)
            end_cli = perf_counter_ns()
            result, size = rpc(server, "tools/call", params, 2*i+1)
            end_call = perf_counter_ns()
            report = result["structuredContent"]
            if run.returncode != int(invalid) or bool(result.get("isError")) != invalid:
                raise RuntimeError((name, run.stderr, report))
            if invalid:
                end = end_call
                svg = b""
            else:
                resource, _ = rpc(server, "resources/read", {"uri": report["uri"]}, 2*i+2)
                svg = base64.b64decode(resource["contents"][0]["blob"], validate=True)
                end = perf_counter_ns()
                if svg != run.stdout.removesuffix(b"\n") or len(svg) != report["bytes"]:
                    raise RuntimeError(f"{name}: CLI and MCP returned different images")
            if i == 0:  # warm up, then compare the machine-readable contracts
                check = subprocess.run([args.cli, "--check", "--json"], input=source.encode(),
                                       capture_output=True, timeout=10)
                if check.returncode != run.returncode or json.loads(check.stdout) != {
                        k: v for k, v in report.items() if k != "uri"}:
                    raise RuntimeError(f"{name}: inconsistent reports")
                continue
            cli.append(end_cli-start)
            call.append(end_call-end_cli)
            fetch.append(end-end_call)
            total.append(end-end_cli)
            responses.append(size)
        # On Linux, read this server's high-water mark, not the client's RSS
        # or the largest child from an earlier workload.
        status = Path(f"/proc/{server.pid}/status")
        peak = next((line.split()[1] for line in status.read_text().splitlines()
                     if line.startswith("VmHWM:")), "-") if status.exists() else "-"
    print(f"{name:14} {percentiles(cli):>13} {percentiles(call):>13} {percentiles(fetch):>13} "
          f"{percentiles(total):>13} {int(median(responses)):>8} {len(svg):>8} {peak:>8}")
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", default="tgw")
    parser.add_argument("--server", default="tgw-mcp")
    parser.add_argument("--samples", type=int, default=100)
    args = parser.parse_args()
    if args.samples < 1:
        parser.error("--samples must be positive")
    print("p50/p95 ms, including pipes and client decoding. Tool and SVG in bytes, server peak in KiB.")
    print("case                     CLI          call         fetch         total     tool      SVG     peak")
    examples = Path(__file__).resolve().parents[1] / "examples"
    reports = {kind: measure(args, kind, (examples / f"{kind}.tgw").read_text(encoding="utf-8"))
               for kind in ("transfer", "asm", "hls", "gtl")}
    checks = [reports["transfer"]["facts"]["lanes"][2]["wave"] == "0.1..0|1.0",
              reports["asm"]["facts"]["states"][0]["exits"][1]["target"] == "wait",
              reports["hls"]["facts"]["operations"][-1]["readable"] == 6,
              reports["gtl"]["facts"]["gates"][-1]["data0"] == "a"]
    measure(args, "clock_100k", "clk: p" + "." * 99999)
    measure(args, "bus_1k", "bus: " + "23456789" * 125)
    measure(args, "bus_crop", "@bounds 4990 5010\nbus: " + "23456789" * 1250)
    measure(args, "fanout", "@gtl\nnot a -> s\n" + "".join(f"and s b{i} -> y{i}\n" for i in range(32)))
    draft = "@wvf\nclk: p... ; node=.a..\n@edge a->b setup\n"
    error = measure(args, "invalid", draft, True)["error"]
    fixed = measure(args, "repaired", draft.replace(".a..", ".a.b"))
    repaired = error["code"] == "wave.undefined_node" and fixed["facts"]["edges"][0]["to"] == "b"
    swapped = measure(args, "swapped", "@gtl\nmux sel b a -> y\n")["facts"]["gates"][0]
    detected = swapped["data0"] == "b" and swapped["data1"] == "a"
    print(f"Fixed-source checks (not model accuracy): first calls {sum(checks)}/4, "
          f"one-edit repair {int(repaired)}/1, valid but reversed mux detected {int(detected)}/1")
    if not (all(checks) and repaired and detected):
        raise SystemExit(1)


if __name__ == "__main__":
    main()
