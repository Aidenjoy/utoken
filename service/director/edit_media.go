package director

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/google/uuid"
	tos "github.com/volcengine/ve-tos-golang-sdk/v2/tos"
	"github.com/volcengine/ve-tos-golang-sdk/v2/tos/enum"
)

const (
	localEditSource = "/api/local-file/"
	editFileRoute   = "/api/director/edit/file/"
	editDemuxers    = "mov,matroska,webm,avi,flv,mpegts,mpeg,mp3,wav,aac,ogg,flac,image2,png_pipe,jpeg_pipe,webp_pipe,gif,bmp_pipe"
)

// editInput 下载媒体快照并流式计算素材版本。站内文件只读取所属用户的上传。
func editInput(ctx context.Context, owner int, rawURL, target string) (path, digest string, err error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil {
		return "", "", errors.New("素材地址无效")
	}
	var source io.ReadCloser
	if u.Host == "" && u.Scheme == "" && strings.HasPrefix(u.Path, localEditSource) {
		localPath, userID, ok := common.LocalUploadPath(strings.TrimPrefix(u.Path, localEditSource))
		if !ok || userID != owner {
			return "", "", errors.New("无权读取素材文件")
		}
		source, err = os.Open(localPath)
		path = localPath
	} else {
		if u.Host == "" && u.Scheme == "" && strings.HasPrefix(u.Path, editFileRoute) {
			id, hash, ok := strings.Cut(strings.TrimPrefix(u.Path, editFileRoute), "/")
			projectID, parseErr := strconv.Atoi(id)
			if !ok || parseErr != nil {
				return "", "", errors.New("成片地址无效")
			}
			signed, signErr := SignEditFile(owner, projectID, hash, false, http.MethodGet)
			if signErr != nil {
				return "", "", signErr
			}
			u, err = url.Parse(signed)
			if err != nil {
				return "", "", err
			}
		}
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", "", errors.New("素材地址必须为站内上传文件或 HTTP(S) URL")
		}
		client := service.GetSSRFProtectedHTTPClient()
		target := u.String()
		taskID, isVideoProxy := strings.CutPrefix(u.Path, "/v1/videos/")
		taskID, hasContent := strings.CutSuffix(taskID, "/content")
		internal := common.CreativeRuntime && u.Scheme+"://"+u.Host == common.CreativeOrigin &&
			isVideoProxy && hasContent && taskID != "" && !strings.Contains(taskID, "/")
		if internal {
			client = directorHTTPClient
			target = relayBaseURL() + u.EscapedPath()
		}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if reqErr != nil {
			return "", "", errors.New("素材下载请求无效")
		}
		if internal {
			req.Header.Set("X-Creative-Media-Owner", strconv.Itoa(owner))
		}
		resp, fetchErr := client.Do(req)
		if fetchErr != nil {
			return "", "", errors.New("无法下载素材")
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return "", "", fmt.Errorf("下载素材失败: HTTP %d", resp.StatusCode)
		}
		source = resp.Body
	}
	if err != nil {
		return "", "", err
	}
	defer source.Close()
	sum := sha256.New()
	var dst io.Writer = sum
	var out *os.File
	if path == "" {
		out, err = os.Create(target)
		if err != nil {
			return "", "", err
		}
		defer out.Close()
		dst = io.MultiWriter(sum, out)
		path = target
	}
	if _, err = io.Copy(dst, source); err != nil {
		return "", "", err
	}
	if out != nil {
		if err = out.Close(); err != nil {
			return "", "", err
		}
	}
	return path, hex.EncodeToString(sum.Sum(nil)), nil
}

// editProbe 保存判断是否可直接使用原视频所需的容器与流信息。
type editProbe struct {
	Format struct {
		Name      string `json:"format_name"`
		Duration  string `json:"duration"`
		StartTime string `json:"start_time"`
	} `json:"format"`
	Streams []struct {
		Codec        string `json:"codec_name"`
		Type         string `json:"codec_type"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		PixelFormat  string `json:"pix_fmt"`
		FrameRate    string `json:"r_frame_rate"`
		AvgFrameRate string `json:"avg_frame_rate"`
		SAR          string `json:"sample_aspect_ratio"`
		FieldOrder   string `json:"field_order"`
		SideData     []struct {
			Rotation int `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
}

// probeEditInput 探测本地快照，不允许媒体描述文件引用外部资源。
func probeEditInput(ctx context.Context, ffmpeg, path string) (editProbe, error) {
	var probe editProbe
	bin := filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	if _, err := os.Stat(bin); err != nil {
		var lookErr error
		bin, lookErr = exec.LookPath("ffprobe")
		if lookErr != nil {
			return probe, errors.New("服务器未安装 ffprobe")
		}
	}
	out, err := exec.CommandContext(ctx, bin, "-v", "error", "-protocol_whitelist", "file",
		"-format_whitelist", editDemuxers, "-show_entries",
		"format=format_name,duration,start_time:stream=codec_name,codec_type,width,height,pix_fmt,r_frame_rate,avg_frame_rate,sample_aspect_ratio,field_order:stream_side_data=rotation",
		"-of", "json", path).Output()
	if err != nil {
		return probe, fmt.Errorf("无法探测视频素材: %w", err)
	}
	return probe, common.Unmarshal(out, &probe)
}

// canReuseEditSource 仅在完整的单片段与导出规格相同时截断编码链路。
func canReuseEditSource(tl editTimeline, probe editProbe, path string, width, height int) bool {
	if len(tl.Clips) != 1 || len(tl.Subtitles) != 0 || len(tl.Stickers) != 0 || strings.TrimSpace(tl.Audio.BgmURL) != "" ||
		(tl.Audio.VoiceVolume > 0 && tl.Audio.VoiceVolume != 1) || len(probe.Streams) != 2 {
		return false
	}
	c := tl.Clips[0]
	f := c.Filter
	if c.Start != 0 || (c.Speed > 0 && c.Speed != 1) || c.Muted || (c.Volume > 0 && c.Volume != 1) ||
		c.Rotate != 0 || c.Flip != "" || c.Crop != nil || f.Preset != "" || f.Brightness != 0 ||
		(f.Contrast != 0 && f.Contrast != 1) || (f.Saturation != 0 && f.Saturation != 1) || f.Temperature != 0 || f.Sharpen {
		return false
	}
	duration, err := strconv.ParseFloat(probe.Format.Duration, 64)
	start, startErr := strconv.ParseFloat(probe.Format.StartTime, 64)
	if err != nil || startErr != nil || start != 0 || c.End < duration-0.001 || c.End > duration+0.001 ||
		!strings.Contains(probe.Format.Name, "mp4") || !hasFastStart(path) {
		return false
	}
	v, a := probe.Streams[0], probe.Streams[1]
	if v.Type == "audio" {
		v, a = a, v
	}
	for _, side := range v.SideData {
		if side.Rotation != 0 {
			return false
		}
	}
	return v.Type == "video" && v.Codec == "h264" && v.PixelFormat == "yuv420p" && v.FieldOrder == "progressive" &&
		v.Width == width && v.Height == height && v.FrameRate == "24/1" && v.AvgFrameRate == "24/1" && v.SAR == "1:1" &&
		a.Type == "audio" && a.Codec == "aac"
}

// hasFastStart 检查 MP4 的 ftyp 和 moov 位于首个媒体数据块之前。
func hasFastStart(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var header [8]byte
	var brand bool
	for offset := int64(0); ; {
		if _, err = f.ReadAt(header[:], offset); err != nil {
			return false
		}
		switch string(header[4:]) {
		case "ftyp":
			brand = true
		case "moov":
			return brand
		case "mdat":
			return false
		}
		size := int64(binary.BigEndian.Uint32(header[:4]))
		if size < 8 {
			return false
		}
		offset += size
	}
}

// editOutput 表示一个工程和内容签名对应的可重用导出。
type editOutput struct {
	url, key, local string
	bucket          string
	tos             *tos.ClientV2
}

// newEditOutput 同一签名使用确定的对象地址，供重复提交和崩溃恢复复用。
func newEditOutput(userID, projectID int, digest string) (editOutput, error) {
	if cfg, ok := common.GetTOSUploadConfig(); ok {
		client, err := newEditTOSClient(cfg)
		return editOutput{
			url: fmt.Sprintf("%s%d/%s", editFileRoute, projectID, digest),
			key: editObjectKey(userID, projectID, digest), bucket: cfg.Bucket, tos: client,
		}, err
	}
	if common.GetEnvOrDefaultBool("CREATIVE_RENDER_REQUIRE_TOS", false) {
		return editOutput{}, errors.New("成片存储未配置 TOS")
	}
	name := fmt.Sprintf("%d_%s.mp4", userID, uuid.NewSHA1(uuid.NameSpaceURL, []byte(digest)))
	return editOutput{url: localEditSource + name, local: filepath.Join(common.LocalUploadDir, name)}, nil
}

// newEditTOSClient 使用现有 TOS 凭证签名渲染对象的上传和下载。
func newEditTOSClient(cfg common.TOSUploadConfig) (*tos.ClientV2, error) {
	return tos.NewClientV2(cfg.Endpoint, tos.WithRegion(cfg.Region),
		tos.WithCredentials(tos.NewStaticCredentials(cfg.AccessKey, cfg.SecretKey)))
}

// editObjectKey 把渲染产物按拥有者和剪辑工程隔离。
func editObjectKey(userID, projectID int, digest string) string {
	return fmt.Sprintf("creative/edits/%d/%d/%s.mp4", userID, projectID, digest)
}

// exists 校验缓存产物仍可访问。存储故障时保留错误供调用方重试。
func (o editOutput) exists(ctx context.Context) (bool, error) {
	if o.tos != nil {
		result, err := o.tos.HeadObjectV2(ctx, &tos.HeadObjectV2Input{Bucket: o.bucket, Key: o.key})
		if tos.StatusCode(err) == http.StatusNotFound {
			return false, nil
		}
		return err == nil && result.ContentLength > 0, err
	}
	info, err := os.Stat(o.local)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil && info.Size() > 0, err
}

// store 流式上传私有成片。本地落盘使用原子改名，避免暴露未完成文件。
func (o editOutput) store(ctx context.Context, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if o.tos != nil {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		_, err = o.tos.PutObjectV2(ctx, &tos.PutObjectV2Input{
			PutObjectBasicInput: tos.PutObjectBasicInput{
				Bucket: o.bucket, Key: o.key, ACL: enum.ACLPrivate,
				ContentLength: info.Size(), ContentType: "video/mp4",
			},
			Content: f,
		})
		return err
	}
	if err = os.MkdirAll(common.LocalUploadDir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(common.LocalUploadDir, "edit-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, copyErr := io.Copy(tmp, f)
	if err = tmp.Close(); err != nil {
		return err
	}
	if copyErr != nil {
		return copyErr
	}
	return os.Rename(tmp.Name(), o.local)
}

// SignEditFile 按当前用户和工程校验归属，生成短期 TOS 访问地址。
func SignEditFile(userID, projectID int, digest string, download bool, method string) (string, error) {
	if len(digest) != 64 {
		return "", os.ErrNotExist
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", os.ErrNotExist
	}
	project, err := model.GetDirectorEditProjectByID(projectID)
	if err != nil || project.UserID != userID {
		return "", os.ErrNotExist
	}
	cfg, ok := common.GetTOSUploadConfig()
	if !ok {
		return "", os.ErrNotExist
	}
	client, err := newEditTOSClient(cfg)
	if err != nil {
		return "", err
	}
	defer client.Close()
	input := &tos.PreSignedURLInput{
		HTTPMethod: enum.HttpMethodType(method), Bucket: cfg.Bucket,
		Key: editObjectKey(userID, projectID, digest), Expires: 300,
	}
	if download {
		input.Query = map[string]string{"response-content-disposition": "attachment; filename=video.mp4"}
	}
	signed, err := client.PreSignedURL(input)
	if err != nil {
		return "", err
	}
	return signed.SignedUrl, nil
}
