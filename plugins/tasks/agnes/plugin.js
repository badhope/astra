export const meta = {
  apiVersion: 1,
  key: "agnes",
  name: "Agnes Video",
  description: {
    en: "Agnes Video 2.5 Flash video generation (OpenAI Videos compatible)",
    zh: "Agnes Video 2.5 Flash 视频生成（兼容 OpenAI Videos 接口）",
  },
  version: "1.0.0",
  author: { name: "Astra" },
  channelTypes: [1],
  models: ["agnes-video-2.5-flash"],
  fetchMode: "per_task",
  upstreams: ["vendor"],
  usageSchema: {
    seconds: { type: "number", unit: "second", description: { en: "Video length in seconds", zh: "视频时长（秒）" } },
    size: { enum: ["720P"], enumLabels: { "720P": { en: "720P", zh: "720P" } }, description: { en: "Output resolution", zh: "输出分辨率" } },
  },
  usageExamples: [
    { label: "4s 720P", facts: { seconds: 4, size: "720P" } },
    { label: "5s 720P", facts: { seconds: 5, size: "720P" } },
  ],
  protocols: ["openai_video"],
};

function plain(value) {
  return value && typeof value === "object" && !Array.isArray(value) ? value : null;
}

function apiRoot(ctx) {
  return String((ctx && ctx.baseUrl) || "https://api.agnes-ai.cn").replace(/\/+$/, "");
}

function videoUrl(task) {
  const data = plain(task && task.data) || {};
  const meta = plain(data.metadata) || {};
  return String(data.url || meta.url || "").trim();
}

function normalizeRequest(ctx) {
  if (!ctx.body || ctx.body.kind !== "json") throw new Error("JSON body required");
  const req = plain(ctx.body.value);
  if (!req) throw new Error("request body must be an object");
  const prompt = String(req.prompt || "").trim();
  if (!prompt) throw new Error("prompt is required");
  const images = Array.isArray(req.images) ? req.images.filter(Boolean) : [];
  const audios = Array.isArray(req.audios) ? req.audios.filter(Boolean) : [];
  let mode = req.mode;
  if (mode === undefined || mode === null || mode === "") {
    if (req.first_frame || req.last_frame) mode = "keyframe";
    else if (images.length || audios.length) mode = "reference";
    else mode = "text";
  }
  if (!["text", "keyframe", "reference"].includes(mode)) throw new Error("mode must be text, keyframe or reference");
  let seconds = req.seconds !== undefined ? req.seconds : req.duration !== undefined ? req.duration : "5";
  seconds = String(seconds);
  if (!/^(4|5|6|7|8|9|10|11|12)$/.test(seconds)) throw new Error("seconds must be a string from 4 to 12");
  let size = String(req.size || "720P");
  let aspect = String(req.aspect_ratio || "16:9");
  const sizeMap = { "1280x720": "16:9", "704x1280": "9:16", "720x1280": "9:16", "720x720": "1:1", "960x720": "4:3", "720x960": "3:4", "1680x720": "21:9" };
  if (sizeMap[size]) { aspect = sizeMap[size]; size = "720P"; }
  const imageList = [];
  for (const item of [req.first_frame, req.last_frame].concat(images)) {
    if (typeof item === "string" && item.trim() && !imageList.includes(item.trim())) imageList.push(item.trim());
  }
  if (req.input_reference && typeof req.input_reference === "string") {
    if (!imageList.includes(req.input_reference.trim())) imageList.push(req.input_reference.trim());
  }
  if (mode === "keyframe" && !req.first_frame && !req.last_frame && imageList.length) {
    if (imageList.length === 1) req.first_frame = imageList[0];
    else { req.first_frame = imageList[0]; req.last_frame = imageList[imageList.length - 1]; }
  }
  if (mode === "reference" && !images.length && !audios.length && imageList.length) images.push(...imageList);
  const body = { model: ctx.upstreamModel || ctx.model || req.model, prompt, seconds, mode, size: "720P", aspect_ratio: aspect, n: 1 };
  if (mode === "keyframe") {
    if (req.first_frame) body.first_frame = req.first_frame;
    if (req.last_frame) body.last_frame = req.last_frame;
    if (!body.first_frame && !body.last_frame) throw new Error("keyframe mode requires first_frame or last_frame");
  }
  if (mode === "reference") {
    if (!images.length && !audios.length) throw new Error("reference mode requires images or audios");
    if (images.length) body.images = images.slice(0, 5);
    if (audios.length) body.audios = audios.slice(0, 3);
  }
  if (req.seed !== undefined) body.seed = Number(req.seed);
  return body;
}

export function buildSubmitRequest(ctx) {
  return {
    url: apiRoot(ctx) + "/v1/videos",
    method: "POST",
    headers: { "Content-Type": "application/json", Accept: "application/json", Authorization: "Bearer " + ctx.apiKey },
    body: normalizeRequest(ctx),
    action: ctx.action || "text_to_video",
  };
}

export function parseSubmitResponse(_ctx, resp) {
  const body = plain(resp && resp.body) || {};
  const taskId = String(body.id || body.video_id || body.task_id || "").trim();
  if (!taskId) throw new Error("Agnes did not return a task id");
  const result = { taskId, taskData: body };
  return result;
}

function requestSeconds(ctx) {
  const req = (ctx && ctx.requestBody) || {};
  const value = Number(req.seconds !== undefined ? req.seconds : req.duration !== undefined ? req.duration : 5);
  return Number.isFinite(value) && value >= 4 && value <= 12 ? value : 5;
}

export function extractUsage(ctx) {
  return { seconds: requestSeconds(ctx), size: "720P" };
}

export function extractUsageOnComplete(_task, _result, body) {
  const data = plain(body) || {};
  const seconds = Number(data.seconds || 0);
  return Number.isFinite(seconds) && seconds > 0 ? { seconds: Math.min(seconds, 12) } : {};
}

export function buildQueryRequest(ctx) {
  return {
    url: apiRoot(ctx) + "/v1/videos/" + encodeURIComponent(ctx.taskId),
    method: "GET",
    headers: { Accept: "application/json", Authorization: "Bearer " + ctx.apiKey },
  };
}

export function parseTaskResult(_ctx, body) {
  const data = plain(body) || {};
  const status = String(data.status || "").toLowerCase();
  const mapped = {
    queued: "QUEUED",
    submitted: "QUEUED",
    pending: "QUEUED",
    processing: "IN_PROGRESS",
    in_progress: "IN_PROGRESS",
    completed: "SUCCESS",
    succeeded: "SUCCESS",
    failed: "FAILURE",
    failure: "FAILURE",
    cancelled: "FAILURE",
  }[status];
  if (!mapped) return { status: "UNKNOWN", reason: "unrecognized status: " + String(data.status || "") };
  const result = { status: mapped };
  const progress = Number(data.progress);
  if (progress > 0 && progress < 100) result.progress = progress + "%";
  if (mapped === "FAILURE") result.reason = (plain(data.error) && (data.error.message || data.error.code)) || data.message || "video generation failed";
  return result;
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" && videoUrl(task) ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  return {
    url: apiRoot(ctx) + "/v1/videos/" + encodeURIComponent(ctx.upstreamTaskId) + "/content",
    method: ctx.clientRequest.method,
    headers: { Authorization: "Bearer " + ctx.apiKey },
  };
}

export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      const body = normalizeRequest(ctx);
      return { kind: "submit", model: ctx.model, action: body.mode === "text" ? "text_to_video" : "image_to_video", requestBody: body };
    },
    render: function (_ctx, task) {
      const data = plain(task.data) || {};
      const statuses = { QUEUED: "queued", IN_PROGRESS: "in_progress", SUCCESS: "completed", FAILURE: "failed" };
      const output = {
        id: task.task_id,
        object: "video",
        model: data.model || "agnes-video-2.5-flash",
        status: statuses[String(task.status || "").toUpperCase()] || "queued",
        progress: Number(String(task.progress || "0").replace("%", "")) || 0,
        created_at: Number(data.created_at || task.created_at || 0),
        seconds: String(data.seconds || ""),
        size: data.size || "720P",
      };
      if (data.completed_at) output.completed_at = Number(data.completed_at);
      const url = videoUrl(task);
      if (url) output.metadata = { url: url };
      if (task.status === "FAILURE") output.error = { code: "video_generation_failed", message: task.fail_reason || "video generation failed" };
      return output;
    },
  },
};
