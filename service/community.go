package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// publicationClient 固定使用项目的安全拨号器和严格 TLS，不转发 Cookie、代理、原站凭证或重定向。
var publicationClient = &http.Client{
	Timeout:       15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{MaxConnsPerHost: 4, IdleConnTimeout: 30 * time.Second,
		DialContext: (&protectedFetchDialer{resolver: net.DefaultResolver, dialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			getProtection: func() (*common.SSRFProtection, bool, error) {
				return &common.SSRFProtection{AllowedPorts: []int{443}, ApplyIPFilterForDomain: true}, true, nil
			}}).DialContext},
}

// publicationBytes 只能对数据库已有的本人成功结果调用，限制协议、内容和下载大小。
func publicationBytes(ctx context.Context, raw string, maxBytes int) ([]byte, error) {
	if strings.HasPrefix(raw, "data:") {
		header, data, _ := strings.Cut(raw, ",")
		if len(data) > base64.StdEncoding.EncodedLen(maxBytes) || header != "data:image/jpeg;base64" && header != "data:image/png;base64" && header != "data:video/mp4;base64" {
			return nil, model.ErrOperation
		}
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil || len(b) == 0 || len(b) > maxBytes {
			return nil, model.ErrOperation
		}
		return b, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" && u.Port() != "443" || u.Fragment != "" {
		return nil, model.ErrOperation
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, model.ErrOperation
	}
	res, err := publicationClient.Do(req)
	if err != nil {
		return nil, model.ErrOperation
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > int64(maxBytes) {
		return nil, model.ErrOperation
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(maxBytes)+1))
	if err != nil || len(data) == 0 || len(data) > maxBytes {
		return nil, model.ErrOperation
	}
	return data, nil
}

// publicationImage 解码并重新编码为纯像素 PNG，去除 EXIF、附加提示词和尾随内容。
func publicationImage(data []byte, pixels int) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "png" && format != "jpeg" || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > pixels {
		return nil, model.ErrOperation
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, model.ErrOperation
	}
	var output bytes.Buffer
	if png.Encode(&output, img) != nil || output.Len() > 24<<20 {
		return nil, model.ErrOperation
	}
	return output.Bytes(), nil
}

// sanitizeVideo 仅允许自包含的常规 MP4。用等长空盒替换描述、定位及自定义元数据，不改变采样偏移。
func sanitizeVideo(b []byte) error {
	if len(b) < 32 || string(b[4:8]) != "ftyp" {
		return model.ErrOperation
	}
	var movie, data, video bool
	var scan func([]byte, int) error
	scan = func(buf []byte, depth int) error {
		if depth > 10 {
			return model.ErrOperation
		}
		for len(buf) > 0 {
			if len(buf) < 8 {
				return model.ErrOperation
			}
			n := int(binary.BigEndian.Uint32(buf))
			if n < 8 || n > len(buf) {
				return model.ErrOperation
			}
			kind, payload := string(buf[4:8]), buf[8:n]
			switch kind {
			case "moov", "trak", "mdia", "minf", "stbl", "dinf", "edts":
				if kind == "moov" && depth == 0 {
					movie = true
				}
				if err := scan(payload, depth+1); err != nil {
					return err
				}
			case "mdat":
				data = depth == 0 && len(payload) > 0
			case "ftyp", "mvhd", "tkhd", "mdhd", "vmhd", "smhd", "stts", "stss", "stsc", "stsz", "stco", "co64", "ctts", "elst", "sdtp", "sgpd", "sbgp", "cslg", "pasp", "btrt":
			case "hdlr":
				if len(payload) < 24 {
					return model.ErrOperation
				}
				handler := string(payload[8:12])
				if handler != "vide" && handler != "soun" {
					return model.ErrOperation
				}
				video = video || handler == "vide"
				clear(payload[24:])
			case "stsd":
				if len(payload) < 16 || binary.BigEndian.Uint32(payload[4:8]) != 1 {
					return model.ErrOperation
				}
				codec := string(payload[12:16])
				if codec != "avc1" && codec != "hvc1" && codec != "hev1" && codec != "mp4a" {
					return model.ErrOperation
				}
			case "dref":
				if len(payload) != 20 || binary.BigEndian.Uint32(payload[4:8]) != 1 || string(payload[12:16]) != "url " || binary.BigEndian.Uint32(payload[16:]) != 1 {
					return model.ErrOperation
				}
			case "udta", "uuid", "free", "skip", "meta", "wide":
				copy(buf[4:8], "free")
				clear(payload)
			default:
				return model.ErrOperation
			}
			buf = buf[n:]
		}
		return nil
	}
	if scan(b, 0) != nil || !movie || !data || !video {
		return model.ErrOperation
	}
	return nil
}

// PreparePublication 先校验所有权，在写事务外获取快照；封面和头像只允许小型本地图片。
func PreparePublication(ctx context.Context, uid int, f model.CommunityQuery, cover string) (model.PublicationMedia, error) {
	var m model.PublicationMedia
	if cover != "" {
		if !strings.HasPrefix(cover, "data:image/") {
			return m, model.ErrOperation
		}
		raw, err := publicationBytes(ctx, cover, 2<<20)
		if err != nil {
			return m, err
		}
		m.Cover, err = publicationImage(raw, 8<<20)
		if err != nil || len(m.Cover) > 4<<20 {
			return m, model.ErrOperation
		}
	}
	if f.ID == 0 {
		return m, nil
	}
	s, err := model.ReadPublicationSource(ctx, uid, f)
	if err != nil {
		return m, err
	}
	data, err := publicationBytes(ctx, s.URL, 24<<20)
	if err != nil {
		return m, err
	}
	m.From = s
	if s.Kind == "video" {
		if err := sanitizeVideo(data); err != nil {
			return m, err
		}
		m.Mime, m.Data = "video/mp4", data
	} else {
		m.Mime = "image/png"
		m.Data, err = publicationImage(data, 16<<20)
	}
	return m, err
}
