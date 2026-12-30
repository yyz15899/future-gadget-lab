+++
date = '2026-12-22T16:07:00+08:00'
draft = false
title = 'LAB LOG #01：用 Hugo + 3D 模型搭建个人立体知识库'
description = '记录从零选型 Hugo、配置 Reimu 二次元暗夜机能风、接入右下角 3D 助手看板娘以及预留 Go 后端向量检索接口的全过程。'
categories = ['后端架构']
tags = ['Go', 'Hugo', '3D Web']
cover = '/images/cover-arcueid-park.jpg'
+++

欢迎来到**未来道具研究所**的第一篇实验记录！

## 架构设计原则
1. **底层极轻**：博客主体采用 Go 编写的 Hugo 静态生成，零运行内存负担。
2. **视觉克制且立体**：全站仅在右下角常驻 1 只高精 3D 看板娘，其余 3D 道具统一收纳在独立的「藏品室」按需加载。
3. **前后端解耦**：正文与导航纯静态托管，向量语义搜索与点赞计数由独立的 Go 服务提供。

```go
package main

import "fmt"

func main() {
    fmt.Println("El Psy Kongroo. Divergence: 1.048596%")
}
```
