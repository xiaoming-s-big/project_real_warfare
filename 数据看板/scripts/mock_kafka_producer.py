import json
import time
from kafka import KafkaProducer

# ==================== 配置区 ====================
KAFKA_BROKERS = ['localhost:9092']
TOPIC = 'short_drama_stats'

def send_mock_data():
    try:
        producer = KafkaProducer(
            bootstrap_servers=KAFKA_BROKERS,
            value_serializer=lambda v: json.dumps(v).encode('utf-8')
        )
        
        mock_msg = {
            "platform": "2048_MOCK",
            "drama_id": 36,
            "drama_name": "2048原创 - 妈妈陪儿子高考【测试推送】",
            "play_count": 203117,
            "uv": 42739,
            "follow_count": 22286,
            "avg_watch_second": 103.36,
            "complete_rate": "36.70%",
            "jump_rate": "39.86%",
            "d1_retention_rate": "5.33%",
            "d7_retention_rate": "0.00%",
            "recommend_convert_rate": "6.45%",
            "buy_count": 5,
            "d1_comment_count": 5,
            "d7_comment_count": 30,
            "stat_date": time.strftime("%Y-%m-%d")
        }

        print(f"🚀 正在发送 Mock 数据到 Topic: {TOPIC} ...")
        print(json.dumps(mock_msg, indent=2, ensure_ascii=False))
        
        future = producer.send(TOPIC, mock_msg)
        result = future.get(timeout=10)
        
        print(f"✅ 发送成功! Partition: {result.partition}, Offset: {result.offset}")
        
    except Exception as e:
        print(f"❌ 发送失败: {e}")
        print("\n提示: 请确保本地已启动 Kafka 服务 (通常通过 Docker 启动)")

if __name__ == "__main__":
    send_mock_data()
