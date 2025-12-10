package model

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ReviewEsDoc 评价文档
type ReviewEsDoc struct {
	// 核心ID字段
	ReviewId int64 `json:"review_id,string"`
	OrderId  int64 `json:"order_id,string"`
	SkuId    int64 `json:"sku_id,string"`
	SpuId    int64 `json:"spu_id,string"`
	StoreId  int64 `json:"store_id,string"`
	UserId   int64 `json:"user_id,string"`
	// 内容字段
	Content      string       `json:"content"`
	Tags         string       `json:"tags"`
	Score        int8         `json:"score,string"`
	ServiceScore int8         `json:"service_score,string"`
	ExpressScore int8         `json:"express_score,string"`
	HasMedia     FlexibleBool `json:"has_media"`
	PicInfo      string       `json:"pic_info"`
	VideoInfo    string       `json:"video_info"`
	// 状态字段
	Status    string       `json:"status"`
	Anonymous FlexibleBool `json:"anonymous"`
	HasReply  FlexibleBool `json:"has_reply"`
	CreateAt  MySQLTime    `json:"create_at"`
	UpdateAt  MySQLTime    `json:"update_at"`
	// 审核字段
	OpReason  string `json:"op_reason"`
	OpRemarks string `json:"op_remarks"`
	OpUser    string `json:"op_user"`
	// 回复字段
	Reply ReplyEsDoc `json:"reply"`
	// 申诉字段
	Appeal AppealEsDoc `json:"appeal"`
}

// ReviewUpdateEsDoc 评价更新文档, 仅包含更新的字段
type ReviewUpdateEsDoc struct {
	// 核心ID字段
	ReviewId int64 `json:"review_id,string"`
	OrderId  int64 `json:"order_id,string"`
	SkuId    int64 `json:"sku_id,string"`
	SpuId    int64 `json:"spu_id,string"`
	StoreId  int64 `json:"store_id,string"`
	UserId   int64 `json:"user_id,string"`
	// 内容字段
	Content      string       `json:"content"`
	Tags         string       `json:"tags"`
	Score        int8         `json:"score,string"`
	ServiceScore int8         `json:"service_score,string"`
	ExpressScore int8         `json:"express_score,string"`
	HasMedia     FlexibleBool `json:"has_media"`
	PicInfo      string       `json:"pic_info"`
	VideoInfo    string       `json:"video_info"`
	// 状态字段
	Status    string       `json:"status"`
	Anonymous FlexibleBool `json:"anonymous"`
	HasReply  FlexibleBool `json:"has_reply"`
	CreateAt  MySQLTime    `json:"create_at"`
	UpdateAt  MySQLTime    `json:"update_at"`
	// 审核字段
	OpReason  string `json:"op_reason"`
	OpRemarks string `json:"op_remarks"`
	OpUser    string `json:"op_user"`
}

// ReplyEsDoc 回复文档
type ReplyEsDoc struct {
	Content   string       `json:"content"`
	HasMedia  FlexibleBool `json:"has_media"`
	PicInfo   string       `json:"pic_info"`
	VideoInfo string       `json:"video_info"`
	CreateAt  MySQLTime    `json:"create_at"`
}

// AppealEsDoc 申诉文档
type AppealEsDoc struct {
	Status    string       `json:"status"`
	Reason    string       `json:"reason"`
	Content   string       `json:"content"`
	HasMedia  FlexibleBool `json:"has_media"`
	PicInfo   string       `json:"pic_info"`
	VideoInfo string       `json:"video_info"`
	OpRemarks string       `json:"op_remarks"`
	OpUser    string       `json:"op_user"`
}

// FlexibleBool 定义一个可灵活解析 bool 字符串或 bool 值的类型
type FlexibleBool bool

func (fb *FlexibleBool) UnmarshalJSON(data []byte) error {
	// 先尝试解析为标准 bool
	var b bool
	if err := json.Unmarshal(data, &b); err == nil {
		*fb = FlexibleBool(b)
		return nil
	}

	// 再尝试解析为字符串："true", "false", "1", "0" 等
	s := strings.ToLower(strings.Trim(string(data), `"`))
	switch s {
	case "true", "1", "on", "yes":
		*fb = true
	case "false", "0", "off", "no", "":
		*fb = false
	default:
		// 如果无法识别，可选择默认值或返回错误
		i, err := strconv.ParseBool(s)
		if err != nil {
			return err // 或者 *fb = false
		}
		*fb = FlexibleBool(i)
	}
	return nil
}

func (fb *FlexibleBool) MarshalJSON() ([]byte, error) {
	if *fb {
		return []byte("true"), nil
	}
	return []byte("false"), nil
}

// MySQLTime 是一个自定义时间类型，用于解析 MySQL 默认格式的时间字符串
type MySQLTime struct {
	time.Time
}

// MySQLDateTimeLayout 定义了 MySQL/Canal 默认的时间格式
const MySQLDateTimeLayout = "2006-01-02 15:04:05"

// UnmarshalJSON 实现了 json.Unmarshaler 接口
func (t *MySQLTime) UnmarshalJSON(b []byte) (err error) {
	s := string(b)
	// 去掉 JSON 字符串两边的双引号
	s = s[1 : len(s)-1]

	// 尝试使用 MySQL 格式解析
	t.Time, err = time.Parse(MySQLDateTimeLayout, s)
	if err != nil {
		// 如果解析失败，返回具体的错误信息
		return fmt.Errorf("parsing time %q failed: %w", s, err)
	}
	return nil
}

// MarshalJSON 确保序列化为 ES 推荐的 ISO 8601 格式
func (t *MySQLTime) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	// 使用 time.RFC3339Nano 格式，这是 ISO 8601 兼容且 ES 推荐的
	formatted := t.Time.Format(time.RFC3339Nano)
	return []byte(fmt.Sprintf(`"%s"`, formatted)), nil
}
