import { balance } from "../src/money";
import { describe, it } from "vitest";

describe("balance", () => { it("sums", () => { balance([1, 2]); }); });
