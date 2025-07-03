import esbuild from "esbuild";

await esbuild.build({
  external: ["pg-native"],
  platform: "node",
  target: "node18",
  entryPoints: ["src/app.ts"],
  keepNames: true,
  minify: true,
  bundle: true,
  legalComments: "none",
  charset: "utf8",
  outfile: "app.js",
});
