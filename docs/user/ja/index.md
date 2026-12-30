# ユーザーガイド

[English](../en/index.md) · [简体中文](../zh-Hans/index.md) · [繁體中文](../zh-Hant/index.md) · [日本語](../ja/index.md) · [한국어](../ko/index.md)

これらのページでは、インストール方法とユーザーが確認できる動作を説明します。
ユーザーに見える内容、利用できる操作、またはワークフローの名称に影響する変更を行う場合は、
まず英語版のページを更新し、その後で各翻訳を要レビューとしてマークしてください。

- [はじめに](getting-started.md)
- [ライブラリ](library.md)
- [記録](record-library.md)
- [作品詳細](work-detail.md)
- [ソース](sources.md)
- [サークル](circles.md)
- [声優](voices.md)
- [あなた向け](for-you.md)
- [見つける](discover.md)
- [翻訳](translation.md)
- [再生](playback.md)
- [設定](settings.md)
- [個人データ](personal-data.md)
- [ワークフロー](workflows.md)

## 製品の原則

- 作品は、ローカル、キャッシュ、追跡済み、リモートの各ソースで利用可能な状態であっても、
  統合された 1 つの項目として表示されます。
- リモートソースが失敗しても、ローカルとキャッシュの状態は引き続き利用できる必要があります。
- リモートソースに対する操作は明示的に行います。同期はソースのデータを更新し、
  キャッシュはキャッシュファイルを実体化し、取得は選択したファイルをローカルの
  データツリーに昇格させます。
- 長時間かかる操作やレビューが必要な操作は、ワークフローに表示されます。

## 関連ドキュメント

- [コアの境界](../../architecture/core-boundaries.md)
- [ソースの存在状態](../../architecture/source-presence.md)
- [フロントエンドのガイドライン](../../development/frontend-guidelines.md)
