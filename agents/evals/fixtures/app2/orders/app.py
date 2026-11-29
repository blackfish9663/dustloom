"""Orders Service: takes orders, stores them in Postgres and Redis, and announces them."""
import json
import os
import uuid

import pika
import psycopg
import redis
from flask import Flask, abort, jsonify, request
from kafka import KafkaProducer

app = Flask(__name__)
r = redis.Redis.from_url(os.environ["REDIS_URL"], db=1)
db = psycopg.connect(os.environ["DATABASE_URL"], autocommit=True)  # database "orders"
producer = KafkaProducer(
    bootstrap_servers=os.environ["KAFKA_BROKERS"].split(","),
    value_serializer=lambda value: json.dumps(value).encode(),
)
rabbit = pika.BlockingConnection(pika.URLParameters(os.environ["AMQP_URL"])).channel()  # vhost /shop


def announce(event, order):
    """Tell other services about an order: Kafka for data, RabbitMQ for tasks."""
    producer.send(f"orders.{event}", order)
    rabbit.basic_publish(exchange="orders", routing_key=f"order.{event}", body=json.dumps(order))


@app.post("/v1/orders")
def create_order():
    order = request.get_json()
    order_id = str(uuid.uuid4())
    order["id"] = order_id
    db.execute("INSERT INTO orders (id, customer, status) VALUES (%s, %s, 'new')",
               (order_id, order.get("customer")))
    for item in order.get("items", []):
        db.execute("INSERT INTO order_items (order_id, sku, price, quantity) VALUES (%s, %s, %s, %s)",
                   (order_id, item["sku"], item["price"], item["quantity"]))
    r.set(f"order:{order_id}", json.dumps(order))
    r.set(f"order:{order_id}:status", "new")
    announce("created", order)
    # The confirmation email is a task for the notifications service.
    rabbit.basic_publish(exchange="", routing_key="emails",
                         body=json.dumps({"template": "order-created", "order": order_id}))
    return jsonify(order), 201


@app.get("/v1/orders/<order_id>")
def get_order(order_id):
    row = db.execute("SELECT id, customer, status FROM orders WHERE id = %s", (order_id,)).fetchone()
    if row is None:
        abort(404)
    items = db.execute("SELECT sku, price, quantity FROM order_items WHERE order_id = %s", (order_id,)).fetchall()
    return jsonify({"id": row[0], "customer": row[1], "status": row[2],
                    "items": [{"sku": s, "price": p, "quantity": q} for s, p, q in items]})


@app.post("/v1/orders/<order_id>/cancel")
def cancel_order(order_id):
    if db.execute("UPDATE orders SET status = 'cancelled' WHERE id = %s", (order_id,)).rowcount == 0:
        abort(404)
    r.set(f"order:{order_id}:status", "cancelled")
    announce("cancelled", {"id": order_id})
    return "", 204
