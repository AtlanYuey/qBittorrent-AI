"""从 models.dev 的公开数据（MIT）生成内置的 AI 服务商目录。

用法：python3 -I tools/catalog.py <models.dev 目录> internal/llm/catalog.json 然后 gzip -9 -n
"""
import json, pathlib, re, sys, tomllib

SRC, OUT = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])

# 常用的放前面：id → (显示名, 接口格式, 接口地址（空表示用目录里的）, 申请密钥的网页)
TOP = [
    ("deepseek", "DeepSeek 深度求索", "openai", "https://api.deepseek.com", "https://platform.deepseek.com/api_keys"),
    ("alibaba-cn", "阿里云百炼（通义千问）", "openai", "", "https://bailian.console.aliyun.com/?tab=model#/api-key"),
    ("volcengine", "火山方舟（豆包）", "openai", "", "https://console.volcengine.com/ark"),
    ("zhipuai", "智谱 GLM", "openai", "", "https://open.bigmodel.cn/usercenter/apikeys"),
    ("moonshotai-cn", "Kimi 月之暗面", "openai", "", "https://platform.moonshot.cn/console/api-keys"),
    ("siliconflow-cn", "硅基流动", "openai", "", "https://cloud.siliconflow.cn/account/ak"),
    ("minimax-cn", "MiniMax", "openai", "https://api.minimaxi.com/v1", "https://platform.minimaxi.com/user-center/basic-information/interface-key"),
    ("tencent-hunyuan", "腾讯混元", "openai", "https://api.hunyuan.cloud.tencent.com/v1", "https://console.cloud.tencent.com/hunyuan/api-key"),
    ("qianfan", "百度千帆（文心）", "openai", "https://qianfan.baidubce.com/v2", "https://console.bce.baidu.com/iam/#/iam/apikey/list"),
    ("stepfun", "阶跃星辰", "openai", "", "https://platform.stepfun.com/interface-key"),
    ("spark", "讯飞星火", "openai", "https://spark-api-open.xf-yun.com/v1", "https://console.xfyun.cn/services/bm4"),
    ("sensenova", "商汤日日新", "openai", "", "https://console.sensecore.cn"),
    ("xiaomi", "小米 MiMo", "openai", "", "https://platform.xiaomimimo.com"),
    ("modelscope", "魔搭 ModelScope", "openai", "", "https://modelscope.cn/my/myaccesstoken"),
    ("qiniu-ai", "七牛云", "openai", "", "https://portal.qiniu.com"),
    ("anthropic", "Claude（Anthropic）", "claude", "https://api.anthropic.com", "https://platform.claude.com/settings/keys"),
    ("openai", "OpenAI（GPT）", "openai", "https://api.openai.com/v1", "https://platform.openai.com/api-keys"),
    ("google", "Google Gemini", "openai", "https://generativelanguage.googleapis.com/v1beta/openai", "https://aistudio.google.com/apikey"),
    ("xai", "xAI（Grok）", "openai", "https://api.x.ai/v1", "https://console.x.ai"),
    ("openrouter", "OpenRouter", "openai", "", "https://openrouter.ai/settings/keys"),
    ("groq", "Groq", "openai", "https://api.groq.com/openai/v1", "https://console.groq.com/keys"),
    ("mistral", "Mistral", "openai", "https://api.mistral.ai/v1", "https://console.mistral.ai/api-keys"),
    ("aihubmix", "AiHubMix", "openai", "https://aihubmix.com/v1", "https://aihubmix.com/token"),
    ("302ai", "302.AI", "openai", "", "https://302.ai"),
    ("nvidia", "NVIDIA NIM", "openai", "", "https://build.nvidia.com/settings/api-keys"),
    ("github-models", "GitHub Models", "openai", "https://models.github.ai/inference", "https://github.com/settings/tokens"),
    ("cerebras", "Cerebras", "openai", "https://api.cerebras.ai/v1", "https://cloud.cerebras.ai"),
    ("togetherai", "Together AI", "openai", "https://api.together.xyz/v1", "https://api.together.ai/settings/api-keys"),
    ("fireworks-ai", "Fireworks AI", "openai", "https://api.fireworks.ai/inference/v1", "https://fireworks.ai/account/api-keys"),
    ("deepinfra", "DeepInfra", "openai", "https://api.deepinfra.com/v1/openai", "https://deepinfra.com/dash/api_keys"),
    ("huggingface", "Hugging Face", "openai", "", "https://huggingface.co/settings/tokens"),
    ("cohere", "Cohere", "openai", "https://api.cohere.ai/compatibility/v1", "https://dashboard.cohere.com/api-keys"),
    ("perplexity", "Perplexity", "openai", "https://api.perplexity.ai", "https://www.perplexity.ai/settings/api"),
    ("moonshotai", "Kimi（国际版）", "openai", "", "https://platform.moonshot.ai/console/api-keys"),
    ("zai", "Z.ai（智谱国际版）", "openai", "", "https://z.ai/manage-apikey/apikey-list"),
    ("alibaba", "阿里云百炼（国际版）", "openai", "", "https://modelstudio.console.alibabacloud.com"),
    ("siliconflow", "SiliconFlow（国际版）", "openai", "", "https://cloud.siliconflow.com/account/ak"),
    ("minimax", "MiniMax（国际版）", "openai", "https://api.minimax.io/v1", "https://platform.minimax.io"),
]
# 装在自己电脑上的模型，不需要密钥。
LOCAL = [
    ("ollama", "Ollama（本机）", "http://127.0.0.1:11434/v1"),
    ("lmstudio", "LM Studio（本机）", "http://127.0.0.1:1234/v1"),
]
# 只给编程工具用的套餐、需要专门登录方式的、不做文字对话的、去除安全限制的，都不收。
SKIP = re.compile(r"coding-plan|code-plan|plan-|codex|chatgpt|copilot|ai-plan|cline-pass|uncens|ablit|refuseless|unrestricted|obscurify|elevenlabs|klingai|klokintegration|^cloudcode$|azure|bedrock|vertex|watsonx|sap-ai|snowflake|databricks|gitlab|^qvac$|^privatemode|^lynkr$")
SKIP_NPM = re.compile(r"azure|bedrock|vertex|gitlab|watsonx|sap-ai|elevenlabs|klingai|qvac|gateway$|ai-gateway|@ai-sdk/google$")


# 实时语音、画图、转写、向量这类模型不能用来对话。
NOTCHAT = re.compile(r"live|realtime|audio|voice|tts|transcri|whisper|embed|rerank|moderat|safeguard|guard|image|imagen|lyria|veo|sora|dall-e|translat|-ocr|banana|healthcare|legal", re.I)


def load(p):
    with open(p, "rb") as f:
        return tomllib.load(f)


def models(pid):
    root = SRC / "providers" / pid / "models"
    out = []
    for f in sorted(root.rglob("*.toml")):
        m = load(f)
        base = {}
        if b := m.get("base_model"):
            p = SRC / "models" / (b + ".toml")
            if p.exists():
                base = load(p)
        if m.get("status") == "deprecated":
            continue
        mod = m.get("modalities") or base.get("modalities") or {}
        if "text" not in mod.get("output", ["text"]) or "text" not in mod.get("input", ["text"]):
            continue
        mid = m.get("id") or str(f.relative_to(root))[:-5]
        if NOTCHAT.search(mid):
            continue
        see = any(x == "image" or x.startswith("image/") for x in mod.get("input", []))
        out.append([mid, m.get("name") or base.get("name") or mid, int(see), str(m.get("release_date") or base.get("release_date") or "")])
    out.sort(key=lambda x: x[3], reverse=True)
    return out


out, seen = [], set()
for pid, name, kind, api, url in TOP:
    d = SRC / "providers" / pid
    meta = load(d / "provider.toml") if d.exists() else {}
    out.append({"id": pid, "name": name, "kind": kind, "base": api or meta["api"], "url": url, "top": True, "models": models(pid) if d.exists() else []})
    seen.add(pid)
for pid, name, api in LOCAL:
    out.append({"id": pid, "name": name, "kind": "openai", "base": api, "local": True, "top": True, "models": []})
    seen.add(pid)
rest = []
for d in sorted((SRC / "providers").iterdir()):
    f = d / "provider.toml"
    if d.name in seen or not f.exists() or SKIP.search(d.name):
        continue
    meta = load(f)
    npm, api = meta.get("npm", ""), meta.get("api", "")
    if not api.startswith("https://") or "$" in api or "{" in api or SKIP_NPM.search(npm):
        continue
    ms = models(d.name)
    if not ms:
        continue
    kind = "claude" if npm == "@ai-sdk/anthropic" else "openai"
    if kind == "claude":  # SDK 会自己加上 /v1
        api = re.sub(r"/v1/?$", "", api)
    rest.append({"id": d.name, "name": meta["name"], "kind": kind, "base": api.rstrip("/"), "url": meta.get("doc", ""), "models": ms})
rest.sort(key=lambda p: p["name"].lower())
out += rest
OUT.write_text(json.dumps(out, ensure_ascii=False, separators=(",", ":")), encoding="utf-8")
print(len(out), "家服务商，", sum(len(p["models"]) for p in out), "个模型，", OUT.stat().st_size, "字节")
