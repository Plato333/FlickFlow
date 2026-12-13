package rabbitmq

import (
	"context"
	"errors"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

type LikeMQ struct {
	ch *amqp.Channel
}

const (
	likeExchange   = "like.events" // 交换机名字
	likeQueue      = "like.events" // 队列名字（开发者习惯）
	likeBindingKey = "like.*"      // 绑定规则

	likeLikeRK   = "like.like"   // 点赞消息的路由键
	likeUnlikeRK = "like.unlike" // 取消点赞消息的路由键
)

type LikeEvent struct { // 定义点赞事件的数据结构
	EventID    string    `json:"event_id"`    // 事件 ID，用于识别这条事件
	Action     string    `json:"action"`      // 发生的动作，例如 like 或 unlike
	UserID     uint      `json:"user_id"`     // 哪个用户触发了事件
	VideoID    uint      `json:"video_id"`    // 涉及哪个视频
	OccurredAt time.Time `json:"occurred_at"` // 事件发生时间
}

// 初始化点赞消息模块
func NewLikeMQ(base *RabbitMQ) (*LikeMQ, error) {
	if base == nil {
		return nil, errors.New("rabbitmq base is nil")
	}
	// 创建一条 Channel
	ch, err := base.NewChannel()
	if err != nil {
		return nil, err
	}
	// 调用DeclareTopic声明点赞Exchange和Queue并绑定，即准备RabbitMQ资源
	if err := DeclareTopic(ch, likeExchange, likeQueue, likeBindingKey); err != nil {
		ch.Close() // 如果准备失败，关闭刚刚创建的 Channel，避免资源泄漏，然后把错误返回给调用者。
		return nil, err
	}
	return &LikeMQ{ch: ch}, nil
}

// 发布点赞事件 （因为 LikeMQ 的首字母是 L，所以开发者用了 l 作为接收者变量名）
func (l *LikeMQ) Like(ctx context.Context, userID, videoID uint) error {
	return l.publish(ctx, "like", likeLikeRK, userID, videoID)
}

// 发布取消点赞事件
func (l *LikeMQ) Unlike(ctx context.Context, userID, videoID uint) error {
	return l.publish(ctx, "unlike", likeUnlikeRK, userID, videoID)
}

// 统一封装消息发布逻辑
func (l *LikeMQ) publish(ctx context.Context, action, routingKey string, userID, videoID uint) error {
	if l == nil || l.ch == nil {
		return errors.New("like mq is not initialized")
	}
	if userID == 0 || videoID == 0 {
		return errors.New("userID and videoID are required")
	}
	id, err := newEventID(16)
	if err != nil {
		return err
	}
	event := LikeEvent{
		EventID:    id,
		Action:     action,
		UserID:     userID,
		VideoID:    videoID,
		OccurredAt: time.Now(),
	}
	return PublishJSON(ctx, l.ch, likeExchange, routingKey, event)
}
