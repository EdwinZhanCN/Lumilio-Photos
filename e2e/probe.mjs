import { execSync } from "node:child_process";
import http from "node:http";
import { chromium } from "playwright";
const sh = (c) => execSync(c, { stdio: "pipe" }).toString().trim();
http.createServer((q, r) => { if (q.url.startsWith("/slow")) setTimeout(() => r.end("ok"), 100); else { r.setHeader("content-type", "text/html"); r.end("<p>hi"); } }).listen(8123);
const b = await chromium.launch(); const p = await b.newPage(); await p.goto("http://localhost:8123/");
let failed = 0; p.on("requestfailed", (r) => { failed++; console.log("  ", new Date().toISOString(), r.failure().errorText); });
const net = process.argv[2];
sh(`docker network create ${net}`); sh(`docker run -d --network ${net} --name ${net} alpine sleep 9999`);
await new Promise((r) => setTimeout(r, 4000)); failed = 0;
for (let i = 0; i < 6; i++) {
  const until = Date.now() + 5000;
const loads = p.evaluate(async (ms) => { const end = Date.now() + ms; while (Date.now() < end) await Promise.all(Array.from({ length: 24 }, () => fetch("/slow?" + Math.random()).catch(() => {}))); }, 5000);
  sh(`docker restart -t 0 ${net}`); await loads;
}
console.log(`${net}: ${failed} aborted loads in 6 restarts; veth addresses: ${sh("ip -6 -o address show type veth") || "none"}`);
await b.close(); process.exit(0);
