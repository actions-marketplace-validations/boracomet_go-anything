import { cents } from "./money";
import _ from "lodash";

export function convert(n: number, to: string): number {
  return to === "usd" ? n : _.round(cents(n) / 100, 2);
}
