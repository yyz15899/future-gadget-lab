# 未来道具研究所 · Future Gadget Lab

> *El Psy Kongroo. Divergence: 1.048596%*

一个融合二次元暗夜机能风、3D 互动看板娘与 AI 语义知识库的个人博客系统：前端基于 **Hugo + Reimu** 深度定制，后端基于 **Go (Gin) + SQLite + Milvus + Doubao Embedding + DeepSeek SSE** 构建。

## 主要特性

- **视觉与交互**
  - 电影海报揭幕式全屏头图（Curtain Reveal）、HUD 分体悬浮导航栏、纯享赏图模式与黄昏粒子氛围
  - 定制「世界线迁越」辉光管加载动画
  - 右下角常驻 3D 助手看板娘（`<model-viewer>`）+ 独立按需加载的 `/collections/` 3D 藏品室
  - 暗夜 Bento 卡片风 `/about/` 档案页与 `/moments/` 实验室动态时间轴
- **AI 知识库与后端能力 (`server/`)**
  - **向量语义检索**（`POST /api/search`）：豆包多模态向量接口 + Milvus REST v2 检索
  - **流式 RAG 问答**（`POST /api/chat/stream`）：检索知识库上下文后经 DeepSeek SSE 流式回答
  - **自动增量索引**：后台监听 `content/`，按 Markdown H2/H3 分块并基于 SHA256 增量同步至 Milvus
  - **社区与统计**：文章阅读量、IP 点赞切换、全站观测数据、热门档案 Top 5、关联推荐、访客评论与动态时间轴
  - **私密在线写作台（`/admin/`）**：支持在线写 Markdown、上传 PNG/JPEG/GIF/WebP 图片、自动触发 Hugo 重建与 Milvus 同步

## 目录结构

```text
.
├── config/_default/params.yml   # Reimu 主题配置与自定义注入
├── content/                     # 博客文章与功能页（about / collections / moments / admin）
├── data/covers.yml              # 随机默认 2D 封面池
├── layouts/                     # 覆盖模板（HUD 导航、世界线加载动画、model3d 短代码）
├── static/                      # 自定义样式、脚本、2D 封面与 3D 模型（.glb）
├── themes/reimu/                # Hugo Reimu 主题（Git Submodule）
└── server/                      # Go + Gin 后端服务
```

## 本地启动

### 1. 克隆仓库（含主题子模块）

```bash
git clone --recurse-submodules https://github.com/yyz15899/future-gadget-lab.git
cd future-gadget-lab
```

### 2. 启动 Hugo 前端

需安装 Hugo Extended 与 Dart Sass：

```bash
hugo server
```

默认访问 `http://localhost:1313/`。

### 3. 启动 Go 后端

复制配置模板并填入自己的密钥与自定义 `ADMIN_TOKEN`：

```bash
cd server
cp .env.example .env
# 编辑 .env，填入 ARK_API_KEY、DEEPSEEK_API_KEY、ADMIN_TOKEN 等
go run .
```

后端默认监听 `http://localhost:8080/`；如需启用向量检索与关联推荐，本地启动 Milvus（默认端口 `19530`）或在 `.env` 中配置 Zilliz Cloud 地址即可。
