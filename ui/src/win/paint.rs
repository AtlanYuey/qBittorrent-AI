//! 用 Direct2D 画图、DirectWrite 排字，结果经 DirectComposition 交给桌面合成。
use crate::gfx::*;
use std::collections::HashMap;
use std::hash::{Hash, Hasher};
use std::mem::ManuallyDrop;
use std::path::Path;
use windows::Win32::Foundation::*;
use windows::Win32::Graphics::Direct2D::Common::*;
use windows::Win32::Graphics::Direct2D::*;
use windows::Win32::Graphics::Direct3D::*;
use windows::Win32::Graphics::Direct3D11::*;
use windows::Win32::Graphics::DirectComposition::*;
use windows::Win32::Graphics::DirectWrite::*;
use windows::Win32::Graphics::Dxgi::Common::*;
use windows::Win32::Graphics::Dxgi::*;
use windows::Win32::Graphics::Imaging::*;
use windows::Win32::System::Com::*;
use windows::core::*;
use windows_numerics::{Matrix3x2, Vector2};

type Rect = crate::gfx::Rect;

/// 和显卡有关的部分，显卡重置后整个重建。
struct Device {
    ctx: ID2D1DeviceContext,
    d3d: ID3D11Device,
    swap: IDXGISwapChain1,
    _comp: IDCompositionDevice,
    _target: IDCompositionTarget,
    brush: ID2D1SolidColorBrush,
    size: (u32, u32),
}

pub struct Paint {
    hwnd: HWND,
    d2: ID2D1Factory1,
    dw: IDWriteFactory5,
    wic: IWICImagingFactory,
    fonts: Option<IDWriteFontCollection1>,
    family: HSTRING,
    round: ID2D1StrokeStyle1,
    fmt: HashMap<(u32, u32, bool), IDWriteTextFormat>,
    lays: HashMap<u64, (IDWriteTextLayout, u32)>,
    paths: HashMap<u64, ID2D1PathGeometry1>,
    images: HashMap<String, ID2D1Bitmap1>,
    dev: Option<Device>,
    pub scale: f32,
    turn: u32,
    /// 用的是软件渲染（没有可用的显卡）。
    pub warp: bool,
}

fn color(c: Color) -> D2D1_COLOR_F {
    D2D1_COLOR_F { r: c.r, g: c.g, b: c.b, a: c.a }
}
fn area(r: Rect) -> D2D_RECT_F {
    D2D_RECT_F { left: r.x, top: r.y, right: r.right(), bottom: r.bottom() }
}
fn rounded(r: Rect, k: f32) -> D2D1_ROUNDED_RECT {
    let k = k.min(r.w / 2.).min(r.h / 2.).max(0.);
    D2D1_ROUNDED_RECT { rect: area(r), radiusX: k, radiusY: k }
}
fn u16s(s: &str) -> u32 {
    s.encode_utf16().count() as u32
}
/// UTF-16 位置换成字节位置。
fn byte_at(s: &str, at: u32) -> usize {
    let mut n = 0;
    for (i, c) in s.char_indices() {
        if n >= at {
            return i;
        }
        n += c.len_utf16() as u32;
    }
    s.len()
}

impl Paint {
    pub fn new(hwnd: HWND, fonts: &Path) -> Result<Paint> {
        unsafe {
            let d2: ID2D1Factory1 = D2D1CreateFactory(D2D1_FACTORY_TYPE_SINGLE_THREADED, None)?;
            let dw: IDWriteFactory5 = DWriteCreateFactory(DWRITE_FACTORY_TYPE_SHARED)?;
            let wic: IWICImagingFactory = CoCreateInstance(&CLSID_WICImagingFactory, None, CLSCTX_INPROC_SERVER)?;
            let round = d2.CreateStrokeStyle(
                &D2D1_STROKE_STYLE_PROPERTIES1 { startCap: D2D1_CAP_STYLE_ROUND, endCap: D2D1_CAP_STYLE_ROUND, dashCap: D2D1_CAP_STYLE_ROUND, lineJoin: D2D1_LINE_JOIN_ROUND, miterLimit: 10., ..Default::default() },
                None,
            )?;
            let mut p = Paint {
                hwnd,
                d2,
                dw,
                wic,
                fonts: None,
                family: h!("Microsoft YaHei UI").clone(),
                round,
                fmt: HashMap::new(),
                lays: HashMap::new(),
                paths: HashMap::new(),
                images: HashMap::new(),
                dev: None,
                scale: 1.,
                turn: 0,
                warp: false,
            };
            if let Ok(c) = p.own_fonts(fonts) {
                p.fonts = Some(c);
                p.family = h!("AtlanYuey Sans SC").clone();
            }
            Ok(p)
        }
    }
    /// 程序自带的界面字体，不需要装进系统。
    unsafe fn own_fonts(&self, dir: &Path) -> Result<IDWriteFontCollection1> {
        unsafe {
            let b = self.dw.CreateFontSetBuilder()?;
            for f in ["AtlanYueySansSC-Regular.ttf", "AtlanYueySansSC-SemiBold.ttf"] {
                let file = self.dw.CreateFontFileReference(&HSTRING::from(dir.join(f).as_os_str()), None)?;
                b.AddFontFile(&file)?;
            }
            let set = b.CreateFontSet()?;
            let c = self.dw.CreateFontCollectionFromFontSet(&set)?;
            let (mut i, mut ok) = (0, BOOL(0));
            c.FindFamilyName(h!("AtlanYuey Sans SC"), &mut i, &mut ok)?;
            if ok.as_bool() { Ok(c) } else { Err(E_FAIL.into()) }
        }
    }
    unsafe fn device(&mut self, w: u32, h: u32) -> Result<()> {
        unsafe {
            let make = |kind| {
                let mut d: Option<ID3D11Device> = None;
                D3D11CreateDevice(None, kind, HMODULE::default(), D3D11_CREATE_DEVICE_BGRA_SUPPORT | D3D11_CREATE_DEVICE_SINGLETHREADED, None, D3D11_SDK_VERSION, Some(&mut d), None, None)?;
                d.ok_or_else(|| Error::from(E_FAIL))
            };
            let d3d = match make(D3D_DRIVER_TYPE_HARDWARE) {
                Ok(d) => d,
                Err(_) => {
                    self.warp = true;
                    make(D3D_DRIVER_TYPE_WARP)?
                }
            };
            let dxgi: IDXGIDevice1 = d3d.cast()?;
            let _ = dxgi.SetMaximumFrameLatency(1);
            let ctx = self.d2.CreateDevice(&dxgi)?.CreateDeviceContext(D2D1_DEVICE_CONTEXT_OPTIONS_NONE)?;
            let factory: IDXGIFactory2 = dxgi.GetAdapter()?.GetParent()?;
            let swap = factory.CreateSwapChainForComposition(
                &d3d,
                &DXGI_SWAP_CHAIN_DESC1 {
                    Width: w,
                    Height: h,
                    Format: DXGI_FORMAT_B8G8R8A8_UNORM,
                    SampleDesc: DXGI_SAMPLE_DESC { Count: 1, Quality: 0 },
                    BufferUsage: DXGI_USAGE_RENDER_TARGET_OUTPUT,
                    BufferCount: 2,
                    Scaling: DXGI_SCALING_STRETCH,
                    SwapEffect: DXGI_SWAP_EFFECT_FLIP_SEQUENTIAL,
                    AlphaMode: DXGI_ALPHA_MODE_PREMULTIPLIED,
                    ..Default::default()
                },
                None,
            )?;
            let comp: IDCompositionDevice = DCompositionCreateDevice(&dxgi)?;
            let target = comp.CreateTargetForHwnd(self.hwnd, true)?;
            let v = comp.CreateVisual()?;
            v.SetContent(&swap)?;
            target.SetRoot(&v)?;
            comp.Commit()?;
            ctx.SetTextAntialiasMode(D2D1_TEXT_ANTIALIAS_MODE_GRAYSCALE);
            let brush = ctx.CreateSolidColorBrush(&D2D1_COLOR_F::default(), None)?;
            self.images.clear();
            self.dev = Some(Device { ctx, d3d, swap, _comp: comp, _target: target, brush, size: (w, h) });
            self.target()
        }
    }
    unsafe fn target(&mut self) -> Result<()> {
        unsafe {
            let d = self.dev.as_ref().unwrap();
            let s: IDXGISurface = d.swap.GetBuffer(0)?;
            let b = d.ctx.CreateBitmapFromDxgiSurface(
                &s,
                Some(&D2D1_BITMAP_PROPERTIES1 {
                    pixelFormat: D2D1_PIXEL_FORMAT { format: DXGI_FORMAT_B8G8R8A8_UNORM, alphaMode: D2D1_ALPHA_MODE_PREMULTIPLIED },
                    dpiX: 96.,
                    dpiY: 96.,
                    bitmapOptions: D2D1_BITMAP_OPTIONS_TARGET | D2D1_BITMAP_OPTIONS_CANNOT_DRAW,
                    ..Default::default()
                }),
            )?;
            d.ctx.SetTarget(&b);
            Ok(())
        }
    }
    /// 准备画一帧。显卡设备是新建的时候返回 true，图片要重新载入。
    pub fn begin(&mut self, w: u32, h: u32) -> Result<bool> {
        unsafe {
            let (w, h) = (w.max(1), h.max(1));
            let mut fresh = false;
            if self.dev.is_none() {
                self.device(w, h)?;
                fresh = true;
            } else if self.dev.as_ref().unwrap().size != (w, h) {
                let d = self.dev.as_mut().unwrap();
                d.ctx.SetTarget(None);
                d.size = (w, h);
                d.swap.ResizeBuffers(0, w, h, DXGI_FORMAT_UNKNOWN, DXGI_SWAP_CHAIN_FLAG(0))?;
                self.target()?;
            }
            self.start();
            Ok(fresh)
        }
    }
    unsafe fn start(&mut self) {
        unsafe {
            let c = &self.dev.as_ref().unwrap().ctx;
            c.SetDpi(96. * self.scale, 96. * self.scale);
            c.BeginDraw();
            c.Clear(Some(&D2D1_COLOR_F::default()));
        }
        self.turn += 1;
        if self.lays.len() > 1500 {
            let t = self.turn;
            self.lays.retain(|_, v| t - v.1 < 3);
        }
        if self.paths.len() > 400 {
            self.paths.clear();
        }
    }
    /// 显示这一帧。失败时丢掉设备，下一帧重建。
    pub fn end(&mut self) -> bool {
        unsafe {
            let Some(d) = &self.dev else { return false };
            let ok = d.ctx.EndDraw(None, None).is_ok() && d.swap.Present(1, DXGI_PRESENT(0)).is_ok();
            if !ok {
                self.lose();
            }
            ok
        }
    }
    pub fn lose(&mut self) {
        self.images.clear();
        self.dev = None;
    }
    /// 最小化时把显存还给系统。
    pub fn trim(&self) {
        if let Some(d) = &self.dev
            && let Ok(x) = d.d3d.cast::<IDXGIDevice3>()
        {
            unsafe { x.Trim() }
        }
    }
    /// 把一帧画到内存里并存成 PNG，自动测试时截图用。
    pub fn shot(&mut self, path: &Path, back: Color, f: &mut dyn FnMut(&mut Paint)) -> Result<()> {
        unsafe {
            let (w, h) = self.dev.as_ref().ok_or(Error::from(E_FAIL))?.size;
            let ctx = self.dev.as_ref().unwrap().ctx.clone();
            let old = ctx.GetTarget()?;
            let make = |o| {
                ctx.CreateBitmap(
                    D2D_SIZE_U { width: w, height: h },
                    None,
                    0,
                    &D2D1_BITMAP_PROPERTIES1 {
                        pixelFormat: D2D1_PIXEL_FORMAT { format: DXGI_FORMAT_B8G8R8A8_UNORM, alphaMode: D2D1_ALPHA_MODE_PREMULTIPLIED },
                        dpiX: 96.,
                        dpiY: 96.,
                        bitmapOptions: o,
                        ..Default::default()
                    },
                )
            };
            let b = make(D2D1_BITMAP_OPTIONS_TARGET)?;
            ctx.SetTarget(&b);
            self.start();
            ctx.Clear(Some(&color(back)));
            f(self);
            let r = ctx.EndDraw(None, None);
            ctx.SetTarget(&old);
            r?;
            let c = make(D2D1_BITMAP_OPTIONS_CPU_READ | D2D1_BITMAP_OPTIONS_CANNOT_DRAW)?;
            c.CopyFromBitmap(None, &b, None)?;
            let m = c.Map(D2D1_MAP_OPTIONS_READ)?;
            let px = std::slice::from_raw_parts(m.bits, (m.pitch * h) as usize);
            let out = png(&self.wic, w, h, m.pitch, px);
            let _ = c.Unmap();
            std::fs::write(path, out?).map_err(|_| Error::from(E_FAIL))
        }
    }
    fn lay(&mut self, f: &Font, s: &str, w: f32) -> Option<IDWriteTextLayout> {
        let mut h = std::collections::hash_map::DefaultHasher::new();
        (s, f.size.to_bits(), f.lh.to_bits(), f.semi, w.to_bits()).hash(&mut h);
        let k = h.finish();
        if let Some(l) = self.lays.get_mut(&k) {
            l.1 = self.turn;
            return Some(l.0.clone());
        }
        let l = unsafe { self.build(f, s, w) }.ok()?;
        self.lays.insert(k, (l.clone(), self.turn));
        Some(l)
    }
    unsafe fn build(&mut self, f: &Font, s: &str, w: f32) -> Result<IDWriteTextLayout> {
        unsafe {
            let k = (f.size.to_bits(), f.lh.to_bits(), f.semi);
            if !self.fmt.contains_key(&k) {
                let weight = if f.semi { DWRITE_FONT_WEIGHT_SEMI_BOLD } else { DWRITE_FONT_WEIGHT_NORMAL };
                let set: IDWriteFontCollection = match &self.fonts {
                    Some(c) => c.cast()?,
                    None => {
                        let mut c = None;
                        self.dw.GetSystemFontCollection(false, &mut c, false)?;
                        c.ok_or(Error::from(E_FAIL))?.cast()?
                    }
                };
                let t = self.dw.CreateTextFormat(&self.family, &set, weight, DWRITE_FONT_STYLE_NORMAL, DWRITE_FONT_STRETCH_NORMAL, f.size, h!("zh-cn"))?;
                // 行高固定，字在行里居中。
                let (mut i, mut ok) = (0, BOOL(0));
                set.FindFamilyName(&self.family, &mut i, &mut ok)?;
                let mut m = DWRITE_FONT_METRICS::default();
                set.GetFontFamily(i)?.GetFirstMatchingFont(weight, DWRITE_FONT_STRETCH_NORMAL, DWRITE_FONT_STYLE_NORMAL)?.GetMetrics(&mut m);
                let em = f.size / m.designUnitsPerEm as f32;
                let (up, down) = (m.ascent as f32 * em, m.descent as f32 * em);
                t.SetLineSpacing(DWRITE_LINE_SPACING_METHOD_UNIFORM, f.lh, (f.lh - up - down) / 2. + up)?;
                self.fmt.insert(k, t);
            }
            let text: Vec<u16> = s.encode_utf16().collect();
            let l = self.dw.CreateTextLayout(&text, &self.fmt[&k], if w.is_finite() { w.max(1.) } else { 1e5 }, 1e6)?;
            l.SetWordWrapping(if w.is_finite() { DWRITE_WORD_WRAPPING_EMERGENCY_BREAK } else { DWRITE_WORD_WRAPPING_NO_WRAP })?;
            Ok(l)
        }
    }
    fn ink(&self, c: Color) -> Option<(&ID2D1DeviceContext, &ID2D1SolidColorBrush)> {
        let d = self.dev.as_ref()?;
        unsafe { d.brush.SetColor(&color(c)) };
        Some((&d.ctx, &d.brush))
    }
    fn blend(&self, a: (f32, f32, Color), b: (f32, f32, Color)) -> Option<(ID2D1RenderTarget, ID2D1LinearGradientBrush)> {
        unsafe {
            let rt: ID2D1RenderTarget = self.dev.as_ref()?.ctx.cast().ok()?;
            let stops = [D2D1_GRADIENT_STOP { position: 0., color: color(a.2) }, D2D1_GRADIENT_STOP { position: 1., color: color(b.2) }];
            let s = rt.CreateGradientStopCollection(&stops, D2D1_GAMMA_2_2, D2D1_EXTEND_MODE_CLAMP).ok()?;
            let p = D2D1_LINEAR_GRADIENT_BRUSH_PROPERTIES { startPoint: Vector2 { x: a.0, y: a.1 }, endPoint: Vector2 { x: b.0, y: b.1 } };
            let b = rt.CreateLinearGradientBrush(&p, None, &s).ok()?;
            Some((rt, b))
        }
    }
    unsafe fn geometry(&mut self, p: &[Seg]) -> Result<ID2D1PathGeometry1> {
        let mut h = std::collections::hash_map::DefaultHasher::new();
        for s in p {
            let v = match *s {
                Seg::Move(x, y) => [1., x, y, 0., 0., 0., 0.],
                Seg::Line(x, y) => [2., x, y, 0., 0., 0., 0.],
                Seg::Cubic(a, b, c, d, e, f) => [3., a, b, c, d, e, f],
                Seg::Close => [4., 0., 0., 0., 0., 0., 0.],
            };
            v.map(f32::to_bits).hash(&mut h);
        }
        let k = h.finish();
        if let Some(g) = self.paths.get(&k) {
            return Ok(g.clone());
        }
        unsafe {
            let g = self.d2.CreatePathGeometry()?;
            let s = g.Open()?;
            s.SetFillMode(D2D1_FILL_MODE_WINDING);
            let v = |x, y| Vector2 { x, y };
            let mut open = false;
            for q in p {
                match *q {
                    Seg::Move(x, y) => {
                        if open {
                            s.EndFigure(D2D1_FIGURE_END_OPEN);
                        }
                        s.BeginFigure(v(x, y), D2D1_FIGURE_BEGIN_FILLED);
                        open = true;
                    }
                    Seg::Line(x, y) if open => s.AddLine(v(x, y)),
                    Seg::Cubic(a, b, c, d, e, f) if open => s.AddBezier(&D2D1_BEZIER_SEGMENT { point1: v(a, b), point2: v(c, d), point3: v(e, f) }),
                    Seg::Close if open => {
                        s.EndFigure(D2D1_FIGURE_END_CLOSED);
                        open = false;
                    }
                    _ => {}
                }
            }
            if open {
                s.EndFigure(D2D1_FIGURE_END_OPEN);
            }
            s.Close()?;
            self.paths.insert(k, g.clone());
            Ok(g)
        }
    }
    unsafe fn decode(&mut self, bytes: &[u8], max: u32) -> Result<(ID2D1Bitmap1, (u32, u32))> {
        unsafe {
            let d = self.dev.as_ref().ok_or(Error::from(E_FAIL))?;
            let st = self.wic.CreateStream()?;
            st.InitializeFromMemory(bytes)?;
            let dec = self.wic.CreateDecoderFromStream(&st, std::ptr::null(), WICDecodeMetadataCacheOnDemand)?;
            let mut src: IWICBitmapSource = dec.GetFrame(0)?.cast()?;
            let (mut w, mut h) = (0, 0);
            src.GetSize(&mut w, &mut h)?;
            if w == 0 || h == 0 {
                return Err(E_FAIL.into());
            }
            if w.max(h) > max {
                let k = max as f64 / w.max(h) as f64;
                let s = self.wic.CreateBitmapScaler()?;
                s.Initialize(&src, ((w as f64 * k) as u32).max(1), ((h as f64 * k) as u32).max(1), WICBitmapInterpolationModeFant)?;
                src = s.cast()?;
            }
            let f = self.wic.CreateFormatConverter()?;
            f.Initialize(&src, &GUID_WICPixelFormat32bppPBGRA, WICBitmapDitherTypeNone, None, 0., WICBitmapPaletteTypeCustom)?;
            // 解码只在这里发生，之后不再引用原始数据。
            Ok((d.ctx.CreateBitmapFromWicBitmap(&f, None)?, (w, h)))
        }
    }
}

/// 编码成 PNG。
pub fn png(wic: &IWICImagingFactory, w: u32, h: u32, stride: u32, px: &[u8]) -> Result<Vec<u8>> {
    unsafe {
        let b = wic.CreateBitmapFromMemory(w, h, &GUID_WICPixelFormat32bppPBGRA, stride, px)?;
        encode(wic, &b.cast()?)
    }
}
pub unsafe fn encode(wic: &IWICImagingFactory, b: &IWICBitmapSource) -> Result<Vec<u8>> {
    unsafe {
        let st = StructuredStorage::CreateStreamOnHGlobal(HGLOBAL::default(), true)?;
        let e = wic.CreateEncoder(&GUID_ContainerFormatPng, std::ptr::null())?;
        e.Initialize(&st, WICBitmapEncoderNoCache)?;
        let mut f = None;
        e.CreateNewFrame(&mut f, std::ptr::null_mut())?;
        let f = f.ok_or(Error::from(E_FAIL))?;
        f.Initialize(None)?;
        f.WriteSource(b, std::ptr::null())?;
        f.Commit()?;
        e.Commit()?;
        let mut n = STATSTG::default();
        st.Stat(&mut n, STATFLAG_NONAME)?;
        let mut out = vec![0u8; n.cbSize as usize];
        st.Seek(0, STREAM_SEEK_SET, None)?;
        let mut got = 0;
        st.Read(out.as_mut_ptr() as _, out.len() as u32, Some(&mut got)).ok()?;
        out.truncate(got as usize);
        Ok(out)
    }
}

impl Canvas for Paint {
    fn extent(&mut self, f: &Font, s: &str, w: f32) -> Extent {
        let Some(l) = self.lay(f, s, w) else { return Extent::default() };
        let mut m = DWRITE_TEXT_METRICS::default();
        unsafe {
            let _ = l.GetMetrics(&mut m);
        }
        let n = m.lineCount.max(1);
        // 往上取一点，避免按这个宽度再排时最后一个字被挤下去。
        Extent { w: (m.widthIncludingTrailingWhitespace * 64.).ceil() / 64., h: n as f32 * f.lh, lines: n as usize }
    }
    fn text(&mut self, f: &Font, s: &str, w: f32, x: f32, y: f32, c: Color) {
        let Some(l) = self.lay(f, s, w) else { return };
        if let Some((g, b)) = self.ink(c) {
            unsafe { g.DrawTextLayout(Vector2 { x, y }, &l, b, D2D1_DRAW_TEXT_OPTIONS_ENABLE_COLOR_FONT) }
        }
    }
    fn caret(&mut self, f: &Font, s: &str, w: f32, i: usize) -> (f32, f32) {
        let Some(l) = self.lay(f, s, w) else { return (0., 0.) };
        let (mut x, mut y, mut m) = (0., 0., DWRITE_HIT_TEST_METRICS::default());
        unsafe {
            let _ = l.HitTestTextPosition(u16s(&s[..i]), false, &mut x, &mut y, &mut m);
        }
        (x, y)
    }
    fn hit(&mut self, f: &Font, s: &str, w: f32, x: f32, y: f32) -> usize {
        let Some(l) = self.lay(f, s, w) else { return 0 };
        let (mut late, mut inside, mut m) = (BOOL(0), BOOL(0), DWRITE_HIT_TEST_METRICS::default());
        unsafe {
            let _ = l.HitTestPoint(x, y, &mut late, &mut inside, &mut m);
        }
        byte_at(s, m.textPosition + if late.as_bool() { m.length } else { 0 })
    }
    fn marks(&mut self, f: &Font, s: &str, w: f32, a: usize, b: usize) -> Vec<Rect> {
        let Some(l) = self.lay(f, s, w) else { return vec![] };
        let (p, n) = (u16s(&s[..a]), u16s(&s[a..b]));
        let mut v = vec![DWRITE_HIT_TEST_METRICS::default(); 16];
        let mut got = 0;
        unsafe {
            if l.HitTestTextRange(p, n, 0., 0., Some(&mut v), &mut got).is_err() {
                v.resize(got as usize, Default::default());
                let _ = l.HitTestTextRange(p, n, 0., 0., Some(&mut v), &mut got);
            }
        }
        v.truncate(got as usize);
        v.iter().map(|m| rect(m.left, m.top, m.width, m.height)).collect()
    }
    fn fill(&mut self, r: Rect, radius: f32, c: Color) {
        if c.a <= 0. || r.w <= 0. || r.h <= 0. {
            return;
        }
        if let Some((g, b)) = self.ink(c) {
            unsafe {
                if radius > 0. { g.FillRoundedRectangle(&rounded(r, radius), b) } else { g.FillRectangle(&area(r), b) }
            }
        }
    }
    fn gradient(&mut self, r: Rect, radius: f32, top: Color, bottom: Color) {
        if let Some((g, b)) = self.blend((r.x, r.y, top), (r.x, r.bottom(), bottom)) {
            unsafe { g.FillRoundedRectangle(&rounded(r, radius), &b) }
        }
    }
    fn stroke(&mut self, r: Rect, radius: f32, width: f32, c: Color) {
        if c.a <= 0. || r.w <= 0. || r.h <= 0. {
            return;
        }
        if let Some((g, b)) = self.ink(c) {
            unsafe { g.DrawRoundedRectangle(&rounded(r.inset(width / 2.), radius - width / 2.), b, width, None) }
        }
    }
    fn path(&mut self, p: &[Seg], r: Rect, width: f32, c: Color) {
        let Ok(p) = (unsafe { self.geometry(p) }) else { return };
        let k = r.w / 24.;
        if k <= 0. {
            return;
        }
        let Some((g, b)) = self.ink(c) else { return };
        unsafe {
            g.SetTransform(&Matrix3x2 { m11: k, m12: 0., m21: 0., m22: k, m31: r.x, m32: r.y });
            if width > 0. { g.DrawGeometry(&p, b, width / k, &self.round) } else { g.FillGeometry(&p, b, None) }
            g.SetTransform(&Matrix3x2::identity());
        }
    }
    fn shade(&mut self, p: &[Seg], r: Rect, a: (f32, f32, Color), b: (f32, f32, Color)) {
        let Ok(p) = (unsafe { self.geometry(p) }) else { return };
        let k = r.w / 24.;
        if k <= 0. {
            return;
        }
        let Some((g, b)) = self.blend(a, b) else { return };
        unsafe {
            g.SetTransform(&Matrix3x2 { m11: k, m12: 0., m21: 0., m22: k, m31: r.x, m32: r.y });
            g.FillGeometry(&p, &b, None);
            g.SetTransform(&Matrix3x2::identity());
        }
    }
    fn load(&mut self, key: &str, bytes: &[u8], max: u32) -> Option<(u32, u32)> {
        let (b, size) = unsafe { self.decode(bytes, max) }.ok()?;
        self.images.insert(key.into(), b);
        Some(size)
    }
    fn unload(&mut self, key: &str) {
        self.images.remove(key);
    }
    fn image(&mut self, key: &str, r: Rect, radius: f32, fit: Fit, alpha: f32) {
        let (Some(d), Some(b)) = (&self.dev, self.images.get(key)) else { return };
        unsafe {
            let s = b.GetPixelSize();
            let (iw, ih) = (s.width as f32, s.height as f32);
            let k = if fit == Fit::Cover { (r.w / iw).max(r.h / ih) } else { (r.w / iw).min(r.h / ih) };
            let (w, h) = (iw * k, ih * k);
            let to = rect(r.x + (r.w - w) / 2., r.y + (r.h - h) / 2., w, h);
            let shape = if fit == Fit::Cover { r } else { to };
            let Ok(g) = self.d2.CreateRoundedRectangleGeometry(&rounded(shape, radius)) else { return };
            let mut p = D2D1_LAYER_PARAMETERS1 {
                contentBounds: area(shape),
                geometricMask: ManuallyDrop::new(g.cast().ok()),
                maskAntialiasMode: D2D1_ANTIALIAS_MODE_PER_PRIMITIVE,
                maskTransform: Matrix3x2::identity(),
                opacity: alpha,
                opacityBrush: ManuallyDrop::new(None),
                layerOptions: D2D1_LAYER_OPTIONS1_NONE,
            };
            d.ctx.PushLayer(&p, None);
            // 不同缩放下都清晰：缩小时用高质量采样。
            let src = area(rect(0., 0., iw * 96. / dpi(b), ih * 96. / dpi(b)));
            d.ctx.DrawBitmap(b, Some(&area(to)), 1., D2D1_INTERPOLATION_MODE_HIGH_QUALITY_CUBIC, Some(&src), None);
            d.ctx.PopLayer();
            ManuallyDrop::drop(&mut p.geometricMask);
        }
    }
    fn push_clip(&mut self, r: Rect) {
        if let Some(d) = &self.dev {
            unsafe { d.ctx.PushAxisAlignedClip(&area(r), D2D1_ANTIALIAS_MODE_PER_PRIMITIVE) }
        }
    }
    fn pop_clip(&mut self) {
        if let Some(d) = &self.dev {
            unsafe { d.ctx.PopAxisAlignedClip() }
        }
    }
}

fn dpi(b: &ID2D1Bitmap1) -> f32 {
    let (mut x, mut y) = (96., 96.);
    unsafe { b.GetDpi(&mut x, &mut y) };
    x
}
