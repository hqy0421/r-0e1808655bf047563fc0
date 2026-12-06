import { byId, make, metric, metrics, request, status, table } from "./widgets.mjs";
import { readDraft } from "./draft.mjs";
import { listFloats, listSteps, miniature } from "./swatch.mjs";

function sideLabel(value) {
  return value === "left" ? "左" : value === "right" ? "右" : "—";
}

function constantTable(ends) {
  const figure = make("details", null, { class: "report-list" });
  figure.append(make("summary", "整圈不换面的经线 · " + ends.length + " 根"));
  if (!ends.length) {
    figure.append(make("p", "这一圈里每根经线都至少换过一次面，没有全程同一面的经线。"));
    return figure;
  }
  figure.append(table(["经号", "整圈所在面", "经色", "连续道数"], ends.map(item => [
    item.end,
    item.face === "front" ? "正面（经在上）" : "背面（纬在上）",
    item.warp_color,
    item.picks + " 道（绕圈持续）",
  ])));
  return figure;
}

function cycleWindow(job, cycle) {
  return {
    left: job.window.left,
    width: job.window.width,
    first_pick: cycle.first_pick,
    picks: cycle.length,
  };
}

export function ringDesk() {
  const form = byId("ring-form");
  const result = byId("ring-result");
  const download = byId("ring-download");
  let lastReport = null;

  download.addEventListener("click", () => {
    if (!lastReport) return;
    const blob = new Blob([JSON.stringify(lastReport, null, 2) + "\n"], { type: "application/json" });
    const link = make("a", null, { href: URL.createObjectURL(blob), download: "ribbonrelay-ring.json" });
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  });

  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (!form.reportValidity()) return;
    const job = readDraft();
    const laps = form.elements.namedItem("laps").valueAsNumber || 2;
    const button = form.querySelector("[type=submit]");
    button.disabled = true;
    try {
      const report = await request("/v1/ring", { job, laps });
      lastReport = report;
      download.disabled = false;
      render(report, job);
      status("ring", "最短循环 " + report.cycle.length + " 道：组织 " +
        report.cycle.structure_period + " 道、纬色 " + report.cycle.weft_period +
        " 道、梭位 2 道，已连续编排 " + report.laps + " 圈。");
    } catch (error) {
      status("ring", error.message, true);
    } finally {
      button.disabled = false;
    }
  });

  function render(report, job) {
    const cycle = report.cycle;
    const carried = report.end_position;
    const head = metrics(
      metric("最短循环", cycle.length + " 道"),
      metric("组织周期", cycle.structure_period + " 道"),
      metric("纬色周期", cycle.weft_period + " 道"),
      metric("梭位周期", cycle.shuttle_period + " 道"),
      metric("接缝后梭位", sideLabel(cycle.seam_side)),
      metric("圈末抬起经", carried.raised.length ? carried.raised.join("、") : "无"),
    );

    const seamNote = make("p", null, { class: "ring-note" });
    seamNote.textContent = "第二圈从第一圈末的升降状态继续：圈末梭位在" +
      sideLabel(carried.side) + "侧，抬起 " +
      (carried.raised.length ? carried.raised.join("、") + " 号经" : "无经抬起") +
      "；挑线按连续坐标编排，不为回到起点另打纬。跨接缝的浮线已合并为一条记录。";

    const swatch = miniature(report.rows, cycleWindow(job, cycle));
    const detail = make("p", "点选织纹可查看经纬坐标与露出的纱线。", { "aria-live": "polite" });
    swatch.querySelector("canvas")?.addEventListener("click", event => {
      const canvas = swatch.querySelector("canvas");
      const box = canvas.getBoundingClientRect();
      const at = Math.floor((event.clientX - box.left) * job.window.width / box.width);
      const py = Math.floor((event.clientY - box.top) * report.rows.length / box.height);
      const cell = report.rows[py]?.cells[at];
      if (cell) detail.textContent = "经 " + (job.window.left + at) + " / 纬 " +
        report.rows[py].pick + " · " + cell.color + " · " +
        (cell.raised ? "经在上" : "纬在上");
    });

    const blocks = [head, seamNote, swatch, detail];
    blocks.push(listFloats(report.floats, "整圈长浮线 · 跨接缝已合成一条"));
    blocks.push(constantTable(report.constant_ends));

    const perLap = make("div", null, { class: "ring-laps" });
    for (let lap = 0; lap < report.laps; lap++) {
      const steps = report.plan.steps.slice(lap * cycle.length, (lap + 1) * cycle.length);
      const label = lap === 0 ? "第一圈挑线（从织机初始下位起）" :
        "第 " + (lap + 1) + " 圈挑线（承接上一圈升降状态）";
      perLap.append(stepDetails(label, steps));
    }
    blocks.push(perLap);

    result.replaceChildren(...blocks);
  }
}

function stepDetails(label, steps) {
  const details = make("details", null, { class: "report-list" });
  details.append(make("summary", label + " · " + steps.length + " 道"));
  details.append(listSteps(steps));
  return details;
}
