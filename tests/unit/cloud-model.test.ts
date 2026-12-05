import { test } from "node:test";
import assert from "node:assert/strict";
import {
  cloudDraft,
  cloudEstimateText,
  cloudInput,
  cloudSpendText,
  gpuChoices,
  limitText,
  type CloudView,
} from "../../src/lib/cloud-model.ts";

const view: CloudView = {
  enabled: true,
  gpu: "L4",
  gpus: [
    { name: "T4", perMinute: 0.0153 },
    { name: "L40S", perMinute: 0.0399 },
  ],
  limit: 10,
  hasToken: true,
  keyStorage: "Encrypted by Windows for your user account",
  month: "2026-12",
  spent: 0.4567,
  songs: 12,
  perMinute: 0.0153,
  pricesChecked: "2026-12-04",
  running: false,
};

test("the cloud form starts from what is saved and sends trimmed tokens", () => {
  const draft = cloudDraft(view);
  assert.deepEqual(draft, { enabled: true, gpu: "L4", limit: "10" });
  assert.deepEqual(cloudInput(draft, " ak-1 ", " as-2 ", false), {
    enabled: true,
    gpu: "L4",
    limit: 10,
    tokenId: "ak-1",
    tokenSecret: "as-2",
    removeToken: false,
  });
  const removed = cloudInput(draft, "ak-1", "as-2", true);
  assert.equal(removed.enabled, false);
  assert.equal(removed.tokenId, "");
  assert.equal(cloudInput({ ...draft, limit: "" }, "", "", false).limit, 0);
  assert.equal(cloudInput({ ...draft, limit: "lots" }, "", "", false).limit, -1);
});

test("the limit and spending are explained in plain words", () => {
  assert.match(limitText("0"), /no limit/);
  assert.match(limitText("5"), /reaches \$5\.00/);
  assert.match(limitText("x"), /from 0 to 1000/);
  const spend = cloudSpendText(view);
  assert.equal(spend.spent, "$0.46");
  assert.equal(spend.songs, "12");
  assert.equal(spend.perMinute, "$0.015");
  assert.equal(spend.limit, "$10.00");
  assert.match(spend.note, /2026-12-04/);
  assert.equal(cloudSpendText({ ...view, limit: 0 }).limit, "None");
  assert.match(cloudSpendText({ ...view, running: true }).note, /running now/);
});

test("a cloud split says how long it takes and what it costs", () => {
  const timed = { known: true, seconds: 41, gpu: "T4", cost: 0.0234 };
  assert.equal(
    cloudEstimateText(timed),
    "It should take about 40 seconds in the cloud and cost about $0.02 on a Modal T4.",
  );
  assert.match(
    cloudEstimateText({ ...timed, known: false, cost: 0.004 }),
    /not been timed there yet\. It should cost under \$0\.01/,
  );
});

test("each graphics card shows its price a minute", () => {
  assert.deepEqual(gpuChoices(view.gpus), [
    { value: "T4", label: "T4, $0.015 a minute, lowest price a minute" },
    { value: "L40S", label: "L40S, $0.040 a minute" },
  ]);
  assert.deepEqual(gpuChoices([{ name: "L4", perMinute: 0.0187 }]), [
    { value: "L4", label: "L4, $0.019 a minute, lowest price a song" },
  ]);
  assert.deepEqual(gpuChoices([]), [{ value: "T4", label: "T4, lowest price a minute" }]);
});
