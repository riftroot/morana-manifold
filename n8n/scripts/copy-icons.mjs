import { cpSync, existsSync, readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";

const src = "nodes/MoranaManifoldResearch";
for (const f of readdirSync(src)) if (f.endsWith(".svg")) cpSync(`${src}/${f}`, `dist/${src}/${f}`);

// Every icon the shipped node and credential name must be in dist, or n8n shows a blank one.
for (const rel of readdirSync("dist", { recursive: true })) {
  if (!rel.endsWith(".js")) continue;
  const file = join("dist", rel);
  for (const [, icon] of readFileSync(file, "utf8").matchAll(/["']file:([^"']+)["']/g))
    if (!existsSync(join(dirname(file), icon))) {
      console.error(`missing icon ${icon} named by ${file}`);
      process.exitCode = 1;
    }
}
