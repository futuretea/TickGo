import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "TickGo",
  slug: "tickgo",
  identifier: "com.futuretea.tickgo",
  version: "0.1.0",
  main: "./cmd/app",
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "frontend/dist",
  bindings: "frontend/src/generated/mygo.ts",
  out: "build",
});
