import { compile } from "svelte/compiler";

export function compileComponent(source: string): string {
  return compile(source).js.code;
}
