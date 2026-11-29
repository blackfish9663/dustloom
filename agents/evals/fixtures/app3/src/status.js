// Order Status service: answers "where is my order?" from Redis.
const express = require("express");
const { createClient } = require("redis");

const redis = createClient({ url: process.env.REDIS_URL, database: 1 });
const app = express();

app.get("/v1/orders/:id/status", async (req, res) => {
  const status = await redis.get(`order:${req.params.id}:status`);
  if (!status) return res.status(404).json({ error: "unknown order" });
  res.json({ id: req.params.id, status });
});

redis.connect().then(() => app.listen(8080));
