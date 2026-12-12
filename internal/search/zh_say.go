package search

// Chinese phrasings understood in search sentences, kept apart so the parser itself is English only.
// Each entry lines up with the English list of the same name in say.go.

var zhKinds = []string{`系统镜像|光盘映像|光盘镜像|镜像`, `电子书`, `压缩包`, `安装包|安装程序`, `视频|影片|录像|电影`, `照片|图片|相片`,
	`音乐|歌曲|音频|录音`, `表格`, `幻灯片|演示文稿`, ``, `\bword\s*文档`, `文档`}

const (
	zhAnyFile  = `文件`
	zhLastDays = `(?:最近|过去|近)\s*(\d{1,4}|[一两三四五六七十半])\s*个?(天|日|周|星期|月|年)(?:内|里)?`
	zhNewest   = `最近|最新|近期|刚才|刚刚`
	zhAtLeast  = `(?:大于|超过)`
	zhBiggest  = `最大|很大|大(?:文件|视频|影片|电影)`
	zhBig      = `最大|很大`
	zhBigWord  = `大` // "large" before a kind, as in "large files"; the kind is kept
	zhFiller   = `帮我|给我|找一?下|找出|找|搜一?下|搜索?|看看|一下|所有|全部|那些|那个|这些|这个|一些|几个|我的|我|` +
		`新(?:建|做|下载|拍|存)的?|(?:打包|下载|上传|生成|制作|做|创建|拍摄?|录制?|保存|收到|修改|编辑|备份|导出|复制|拷贝|上传)(?:过|好|完|了)*|` +
		`的|了|过|里面`
	zhIn = `里` // trailing "in", as in "in the storage pool"
)

var zhDigits = map[string]int{"一": 1, "两": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "十": 10, "半": 0}

// zhHalf is "half", as in "the last half year"
const zhHalf = "半"

var zhUnits = map[string]string{"天": "day", "日": "day", "周": "week", "星期": "week", "月": "month", "年": "year"}

var zhDays = []string{`今天`, `昨天`, `前天`, `本周|这周|这个?星期`, `上周|上个?星期`, `本月|这个月`, `上个?月`, `今年`, `去年`}
