package job

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	es "github.com/elastic/go-elasticsearch/v9"
	"github.com/elastic/go-elasticsearch/v9/esapi"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/segmentio/kafka-go"
	"io"
	"review-job/internal/conf"
	"review-job/internal/job/model"
	"strings"
)

// 评价数据流处理任务

// 评价索引映射JSON字符串
//
//go:embed model/biz-review.json
var indexMappingJSON []byte

// ReviewWorker 处理评价数据的工作者，实现transport.Server接口
type ReviewWorker struct {
	kafkaReader *kafka.Reader
	esClient    *ESClient
	log         *log.Helper
}

// ESClient Elasticsearch客户端
type ESClient struct {
	*es.TypedClient
	index string
}

// Msg Kafka消息
type Msg struct {
	IsDdl    bool                     `json:"isDdl"`    // 是否是DDL操作S
	Database string                   `json:"database"` // 数据库名称
	Table    string                   `json:"table"`    // 表名称
	Type     string                   `json:"type"`     // 数据库操作类型，insert、update、delete
	Data     []map[string]interface{} `json:"data"`     // 数据库操作数据

}

// NewReviewWorker 构造函数
func NewReviewWorker(kafkaReader *kafka.Reader, esClient *ESClient, logger log.Logger) *ReviewWorker {
	return &ReviewWorker{
		kafkaReader: kafkaReader,
		esClient:    esClient,
		log:         log.NewHelper(logger),
	}
}

// NewESClient 构造函数
func NewESClient(cfg *conf.Elasticsearch) (*ESClient, error) {
	client, err := es.NewTypedClient(
		es.Config{
			Addresses: []string{cfg.Addr},
		},
	)
	if err != nil {
		return nil, err
	}
	return &ESClient{
		TypedClient: client,
		index:       cfg.Index,
	}, nil
}

// NewKafkaReader 构造函数
func NewKafkaReader(cfg *conf.Kafka) *kafka.Reader {
	return kafka.NewReader(kafka.ReaderConfig{
		Brokers: cfg.Brokers,
		Topic:   cfg.Topic,
		GroupID: cfg.GroupId,
	})
}

// Start 启动工作者，kratos框架启动后自动调用
func (w *ReviewWorker) Start(ctx context.Context) error {
	w.log.Infof("start review worker")
	// 确保索引存在
	if err := w.esClient.ensureIndexExists(ctx); err != nil {
		return fmt.Errorf("failed to ensure index exists: %w", err)
	}
	// 开始消费评价数据
	for {
		// 1. 从Kafka中消费评价数据
		msg, err := w.kafkaReader.ReadMessage(ctx)
		if errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			w.log.Errorf("read message from kafka failed: %v", err)
			continue
		}
		// 2. 解析评价数据
		m := &Msg{}
		if err := json.Unmarshal(msg.Value, m); err != nil {
			w.log.Errorf("unmarshal message failed: %v", err)
			continue
		}
		// 3. 索引评价数据到Elasticsearch
		// 3.1 不处理DDL操作和非评价数据库操作
		if m.IsDdl || m.Database != "biz_review" {
			w.log.Errorf("invalid message: %v", m)
			continue
		}
		// 3.2 不处理空数据
		if len(m.Data) == 0 {
			w.log.Infof("empty data: %v", m)
			continue
		}
		// 3.3 根据表名将消息路由到不同的处理函数
		if err := w.routeMessageByTable(ctx, m); err != nil {
			w.log.Errorf("route message by table failed: %v", err)
			continue
		}
		w.log.Infof("successfully processed %s event for table %s at offset %d", m.Type, m.Table, msg.Offset)
	}
}

// Stop 停止工作者，kratos框架停止前自动调用
func (w *ReviewWorker) Stop(ctx context.Context) error {
	w.log.Infof("stop review worker")
	// 关闭Kafka消费者
	if err := w.kafkaReader.Close(); err != nil {
		return fmt.Errorf("close kafka reader failed: %w", err)
	}
	return nil
}

// routeMessageByTable 根据表名将消息路由到不同的处理函数
func (w *ReviewWorker) routeMessageByTable(ctx context.Context, m *Msg) error {
	switch m.Table {
	case "review_info":
		// 主表变更：可能是 INSERT/UPDATE/DELETE
		return w.esClient.IndexReview(ctx, m.Type, m.Data)

	case "review_reply_info":
		// 回复表变更：局部更新 'reply' 嵌套对象
		return w.esClient.UpdateSubDoc(ctx, "reply", m.Data)

	case "review_appeal_info":
		// 申诉表变更：局部更新 'appeal' 嵌套对象
		return w.esClient.UpdateSubDoc(ctx, "appeal", m.Data)

	default:
		w.log.Errorf("unhandled table: %s", m.Table)
		return nil
	}
}

// ensureIndexExists 确保索引存在
func (client *ESClient) ensureIndexExists(ctx context.Context) error {
	// 检查索引是否存在
	exit, err := client.Indices.Exists(client.index).Do(ctx)
	if err != nil {
		return fmt.Errorf("check index exists failed: %w", err)
	}
	// 索引不存在，创建索引
	req := esapi.IndicesCreateRequest{
		Index: client.index,
		Body:  strings.NewReader(string(indexMappingJSON)),
	}
	if !exit {
		// 发送创建索引请求
		res, err := req.Do(ctx, client)
		if err != nil {
			return fmt.Errorf("create index failed: %w", err)
		}
		if res.IsError() {
			return fmt.Errorf("create index failed: %s", res)
		}
		log.Debugf("create index success: %s", client.index)
	}
	return nil
}

// IndexReview 索引评价数据
func (client *ESClient) IndexReview(ctx context.Context, opType string, data []map[string]interface{}) error {
	// 索引评价数据
	for _, d := range data {
		reviewId := d["review_id"].(string)
		switch opType {
		case "DELETE":
			// 检查评价是否存在
			exit, err := client.Exists(client.index, reviewId).Do(ctx)
			if err != nil {
				return fmt.Errorf("check review exists failed: %w", err)
			}
			// 评价不存在，忽略删除操作
			if exit {
				_, err := client.Delete(client.index, reviewId).Do(ctx)
				if err != nil {
					return fmt.Errorf("delete review failed: %w", err)
				}
			}
		case "UPDATE":
			doc, err := convertInfoToDoc(d, "review_update")
			if err != nil {
				return fmt.Errorf("convert review info to doc failed: %w", err)
			}
			doc = doc.(*model.ReviewUpdateEsDoc)
			_, err = client.Update(client.index, reviewId).Doc(doc).Do(ctx)
			if err != nil {
				return fmt.Errorf("index review failed: %w", err)
			}
		default:
			doc, err := convertInfoToDoc(d, "review")
			if err != nil {
				return fmt.Errorf("convert review info to doc failed: %w", err)
			}
			doc = doc.(*model.ReviewEsDoc)
			fmt.Printf("doc: %v\n", doc)
			_, err = client.Index(client.index).Document(doc).Id(reviewId).Do(ctx)
			if err != nil {
				return fmt.Errorf("index review failed: %w", err)
			}
		}
	}

	return nil
}

// convertInfoToDoc 将 Canal 的 Map 数据转换为 AppealEsDoc 结构体
func convertInfoToDoc(data map[string]interface{}, modelName string) (interface{}, error) {
	// 1. 将 Map 重新编码为 JSON
	jsonBytes, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal map data: %w", err)
	}
	// 2. 根据模型名称创建目标结构体
	var doc interface{}
	switch modelName {
	case "review":
		doc = &model.ReviewEsDoc{}
	case "review_update":
		doc = &model.ReviewUpdateEsDoc{}
	case "appeal":
		doc = &model.AppealEsDoc{}
	case "reply":
		doc = &model.ReplyEsDoc{}
	default:
		return nil, fmt.Errorf("unhandled model name: %s", modelName)
	}
	// 3. 将 JSON 解码到目标结构体
	if err := json.Unmarshal(jsonBytes, doc); err != nil {
		return nil, fmt.Errorf("failed to unmarshal to AppealEsDoc: %w", err)
	}
	return doc, nil
}

// UpdateSubDoc 更新评价数据中的子文档
func (client *ESClient) UpdateSubDoc(ctx context.Context, subDoc string, data []map[string]interface{}) error {
	// 更新评价数据中的子文档
	for _, d := range data {
		// 1. 获取评价ID
		reviewId := d["review_id"].(string)
		// 2. 转换子文档数据
		subDocUpdateData, err := convertInfoToDoc(d, subDoc)
		if err != nil {
			return fmt.Errorf("convert %s info to doc failed: %w", subDoc, err)
		}

		switch subDoc {
		case "appeal":
			subDocUpdateData = subDocUpdateData.(*model.AppealEsDoc)
		case "reply":
			subDocUpdateData = subDocUpdateData.(*model.ReplyEsDoc)
		default:
			return fmt.Errorf("unhandled subdoc name: %s", subDoc)
		}
		updateBody := map[string]interface{}{
			subDoc: subDocUpdateData,
		}
		// 3. 更新子文档
		_, err = client.Update(client.index, reviewId).Doc(updateBody).Do(ctx)
		if err != nil {
			return fmt.Errorf("update %s subdoc failed: %w", subDoc, err)
		}

	}
	return nil
}
