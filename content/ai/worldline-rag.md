+++
date = '2026-12-23T11:00:00+08:00'
draft = false
title = 'LAB LOG #02：Go 向量检索与 Markdown 知识库联动备忘'
description = '规划本地 Markdown 笔记的增量 Hash 切片、Embedding 入库 SQLite，以及与前端 Alt+K 搜索弹窗的接口协议。'
categories = ['AI 实验']
tags = ['AI Agent', 'RAG', 'SQLite']
cover = '/images/cover-arcueid-sunset.jpg'
+++

这篇备忘用来记录后续 Go 后端向量检索与点赞接口的最小协议，等心情好随时开写！

## 接口约定
* `POST /api/search`：输入自然语言问题，返回最相关的 5 篇知识库文章摘要与跳转路径。
* `GET /api/posts/:slug/meta` & `POST /api/posts/:slug/like`：读取与记录点赞和阅读量。
* `GET /api/stats`：为顶部辉光管提供全站文章与访问统计。
