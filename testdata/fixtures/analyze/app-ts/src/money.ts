import { z } from "zod";
import { convert } from "./rates";

const Amount = z.number().finite();

export function balance(amounts: number[]): number {
  let sum = 0;
  for (const a of amounts) sum += Amount.parse(a);
  return convert(sum, "usd");
}

export function cents(n: number): number {
  return Math.round(n * 100);
}
