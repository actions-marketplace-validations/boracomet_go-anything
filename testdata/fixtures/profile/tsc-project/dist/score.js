"use strict";
// Scores for the profile fixture: a tsc build of this file is run as `node dist/main.js`.
// dist/ and its maps are committed, so the tests need node and not tsc; rebuild with
// `npx tsc -p .` after editing a source here.
Object.defineProperty(exports, "__esModule", { value: true });
exports.WEIGHT = void 0;
exports.scoreAll = scoreAll;
/** One value's weight. */
exports.WEIGHT = 0.5;
/**
 * Adds up a score for every value, the way a hot loop would.
 */
function scoreAll(values) {
    let total = 0;
    for (const v of values) {
        for (let r = 0; r < 200; r++) {
            total += Math.sin(v * exports.WEIGHT * r) * Math.cos(v + r) + Math.sqrt(Math.abs(v) + r);
        }
    }
    return total;
}
//# sourceMappingURL=score.js.map