package rabbitmq

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"feedsystem_video_go/internal/config"
	"log"
	"strconv"
	"time"

	// 这是 Go 的 RabbitMQ 客户端库，amqp 是我们给这个包起的别名,后续可以使用 amqp.Dial()、amqp.Connection、amqp.Channel 等功能
	amqp "github.com/rabbitmq/amqp091-go"
)

// RabbitMQ结构体
// RabbitMQ 只管理 Connection，Channel 由各组件按需创建
type RabbitMQ struct {
	Conn *amqp.Connection
}

// 传参类型：cfg 是 RabbitMQ 的配置信息，后面是返回值类型（多返回值 + 显式 error）
func NewRabbitMQ(cfg *config.RabbitMQConfig) (*RabbitMQ, error) {
	if cfg == nil {
		return nil, errors.New("rabbitmq config is nil")
	}
	url := "amqp://" + cfg.Username + ":" + cfg.Password + "@" + cfg.Host + ":" + strconv.Itoa(cfg.Port) + "/"
	conn, err := amqp.Dial(url) // 通过 RabbitMQ 客户端库，向指定地址的 RabbitMQ 服务发起连接。
	if err != nil {
		return nil, err
	}
	return &RabbitMQ{Conn: conn}, nil
}

// 关闭connection
func (r *RabbitMQ) Close() error {
	if r == nil {
		return nil
	}
	if r.Conn != nil {
		return r.Conn.Close()
	}
	return nil
}

// 建立AMQP信道Channel
func (r *RabbitMQ) NewChannel() (*amqp.Channel, error) {
	if r == nil || r.Conn == nil {
		return nil, errors.New("rabbitmq connection is not initialized")
	}
	return r.Conn.Channel()
}

// 建立交换机、队列，以及它们之间的绑定关系
func DeclareTopic(ch *amqp.Channel, exchange string, queue string, bindingKey string) error {
	if ch == nil {
		return errors.New("channel is not initialized")
	}
	if exchange == "" || queue == "" || bindingKey == "" {
		return errors.New("exchange/queue/bindingKey is required")
	}
	// 第一步：创建交换机（ExchangeDeclare是第三方库提供的方法）
	if err := ch.ExchangeDeclare(
		exchange, // 交换机名称
		"topic",  // 交换机类型，Routing Key 模式匹配
		true,     // durable（持久化，RabbitMQ 重启后仍保留）
		false,    // 不自动删除交换机
		false,    // 允许客户端直接向它发布消息
		false,    // 等待服务器响应声明结果
		nil,      // 不额外传递参数
	); err != nil {
		return err
	}
	//第二步：创建队列Queue
	q, err := ch.QueueDeclare(
		queue, // 队列名称
		true,  // 队列持久化
		false, // 不自动删除队列
		false, // 不设置为连接专属队列
		false, // 等待 RabbitMQ 服务器响应
		amqp.Table{"x-dead-letter-exchange": DLXExchange}, //amqp.Table 是 RabbitMQ 客户端库提供的一种数据结构，可以理解为一个用于存放键值对的 Map
	) //这意味着当队列中的某些消息变成死信时，RabbitMQ 可以将它们重新路由到指定的死信交换机
	if err != nil {
		return err
	}
	//第三步：把 Exchange 和 Queue 绑定起来
	if err := ch.QueueBind(
		q.Name,     // 队列名称
		bindingKey, // 绑定时使用的路由规则
		exchange,   // 交换机名称
		false,      // 不等待服务端响应
		nil,        // 没有额外参数
	); err != nil {
		return err
	}
	// 第四步：声明死信交换机（具体在dlx.go中）
	if err := DeclareDLX(ch, queue); err != nil {
		log.Printf("DLX declare failed for %s: %v", queue, err)
	}
	return nil
}

// 把数据发送到 RabbitMQ
func PublishJSON(ctx context.Context, ch *amqp.Channel, exchange string, routingKey string, payload any) error {
	if ch == nil {
		return errors.New("channel is not initialized")
	}
	if exchange == "" || routingKey == "" {
		return errors.New("exchange and routingKey are required")
	}
	// 将 Go 数据转换成 JSON（因为RabbitMQ 发送的消息主体需要使用字节数据，因此需要先进行转换）
	b, err := json.Marshal(payload) // Marshal是 Go 标准库 encoding/json 提供的函数,作用是将 Go 中的数据转换成 JSON 格式的字节切片（[]byte）
	if err != nil {
		return err
	}
	// 真正发送消息（调用的是第三方 RabbitMQ 库提供的方法。）
	return ch.PublishWithContext(ctx, exchange, routingKey, false, false, amqp.Publishing{
		ContentType:  "application/json", // 告诉消费者消息内容是 JSON
		DeliveryMode: amqp.Persistent,    // 消息投递模式，这里设置为持久化
		Timestamp:    time.Now(),         // 消息时间戳
		Body:         b,                  // 真正的消息内容，也就是前面序列化得到的 b
	})
}

// 生成随机事件 ID
func newEventID(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
