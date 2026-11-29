use std::ffi::{CStr, CString, c_char, c_void};
use std::path::{Path, PathBuf};
use std::rc::Rc;
use std::{mem, ptr};

use libloading::Library;

const ABI_VERSION: u32 = 1;
const MAX_SOURCES: usize = 8;
const STATUS_OK: i32 = 0;
const STATUS_OUT_OF_MEMORY: i32 = 6;
const INTERLEAVED: i32 = 1;

#[repr(C)]
struct ErrorInfo {
    size: u32,
    code: i32,
    message: [c_char; 1024],
}

#[repr(C)]
struct ContextConfig {
    size: u32,
    model_path: *const c_char,
    device: *const c_char,
    cpu_threads: i32,
}

#[repr(C)]
struct AudioView {
    size: u32,
    samples: *const f32,
    n_samples: u64,
    n_channels: u32,
    sample_rate: u32,
    layout: i32,
    reserved: u32,
}

#[repr(C)]
struct Progress {
    size: u32,
    pass: i32,
    total: i32,
    fraction: f32,
}

type ProgressCallback = unsafe extern "C" fn(*mut c_void, *const Progress);
type CancelCallback = unsafe extern "C" fn(*mut c_void) -> i32;

#[repr(C)]
struct Request {
    size: u32,
    input: AudioView,
    shifts: i32,
    overlap: f32,
    seed: u32,
    on_progress: Option<ProgressCallback>,
    should_cancel: Option<CancelCallback>,
    callback_user: *mut c_void,
}

#[repr(C)]
struct Separation {
    size: u32,
    samples: *mut f32,
    n_sources: u32,
    n_channels: u32,
    n_samples: u64,
    sample_rate: u32,
    reserved: u32,
}

#[repr(C)]
struct ModelInfo {
    size: u32,
    name: *const c_char,
    backend: *const c_char,
    n_sources: u32,
    source_names: [*const c_char; MAX_SOURCES],
    sample_rate: u32,
    audio_channels: u32,
    n_models: u32,
    segment_samples: u32,
    architecture: *const c_char,
}

enum Opaque {}

#[repr(C)]
struct Api {
    size: u32,
    abi_version: u32,
    runtime_version: unsafe extern "C" fn() -> *const c_char,
    error_init: unsafe extern "C" fn(*mut ErrorInfo),
    context_config_init: unsafe extern "C" fn(*mut ContextConfig),
    audio_view_init: unsafe extern "C" fn(*mut AudioView),
    request_init: unsafe extern "C" fn(*mut Request),
    result_init: unsafe extern "C" fn(*mut Separation),
    model_info_init: unsafe extern "C" fn(*mut ModelInfo),
    context_create:
        unsafe extern "C" fn(*const ContextConfig, *mut *mut Opaque, *mut ErrorInfo) -> i32,
    context_destroy: unsafe extern "C" fn(*mut Opaque),
    model_info: unsafe extern "C" fn(*mut Opaque, *mut ModelInfo, *mut ErrorInfo) -> i32,
    separate:
        unsafe extern "C" fn(*mut Opaque, *const Request, *mut Separation, *mut ErrorInfo) -> i32,
    result_free: unsafe extern "C" fn(*mut Separation),
}

type GetApi = unsafe extern "C" fn(u32) -> *const Api;

pub fn library_name() -> &'static str {
    if cfg!(windows) {
        "stems.dll"
    } else if cfg!(target_os = "macos") {
        "libstems.dylib"
    } else {
        "libstems.so"
    }
}

#[cfg(windows)]
fn open_library(path: &Path) -> Result<Library, libloading::Error> {
    use libloading::os::windows;
    let flags =
        windows::LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | windows::LOAD_LIBRARY_SEARCH_DEFAULT_DIRS;
    unsafe { windows::Library::load_with_flags(path, flags).map(Into::into) }
}

#[cfg(not(windows))]
fn open_library(path: &Path) -> Result<Library, libloading::Error> {
    unsafe { Library::new(path) }
}

struct Loaded {
    api: *const Api,
    _library: Library,
}

#[derive(Clone)]
pub struct Runtime {
    loaded: Rc<Loaded>,
}

impl Runtime {
    pub fn load(folder: &Path) -> Result<Self, String> {
        let path: PathBuf = folder.join(library_name());
        if !path.is_absolute() {
            return Err("the separation engine folder must be a full path".into());
        }
        let library = open_library(&path)
            .map_err(|e| format!("the separation engine could not be loaded: {e}"))?;
        let api = unsafe {
            let get: libloading::Symbol<GetApi> = library
                .get(b"stems_get_api\0")
                .map_err(|e| format!("the separation engine is not usable: {e}"))?;
            get(ABI_VERSION)
        };
        if api.is_null() {
            return Err("the separation engine speaks a different version".into());
        }
        let (size, version) = unsafe { ((*api).size, (*api).abi_version) };
        if version != ABI_VERSION || (size as usize) < mem::size_of::<Api>() {
            return Err("the separation engine speaks a different version".into());
        }
        Ok(Self {
            loaded: Rc::new(Loaded {
                api,
                _library: library,
            }),
        })
    }

    fn api(&self) -> &Api {
        unsafe { &*self.loaded.api }
    }
}

fn text_of(pointer: *const c_char) -> String {
    if pointer.is_null() {
        return String::new();
    }
    unsafe { CStr::from_ptr(pointer) }
        .to_string_lossy()
        .into_owned()
}

fn describe(error: &ErrorInfo, status: i32) -> String {
    if status == STATUS_OUT_OF_MEMORY {
        return "there was not enough memory for the separation".into();
    }
    let bytes: Vec<u8> = error
        .message
        .iter()
        .take_while(|c| **c != 0)
        .map(|c| *c as u8)
        .collect();
    let text = String::from_utf8_lossy(&bytes).trim().to_string();
    if text.is_empty() {
        format!("the separation engine failed with code {status}")
    } else {
        text
    }
}

pub struct Model {
    runtime: Runtime,
    context: *mut Opaque,
    pub sources: Vec<String>,
    pub backend: String,
}

unsafe extern "C" fn relay(user: *mut c_void, progress: *const Progress) {
    if user.is_null() || progress.is_null() {
        return;
    }
    let notify = unsafe { &mut *user.cast::<&mut dyn FnMut(f32)>() };
    let fraction = unsafe { (*progress).fraction };
    notify(fraction.clamp(0.0, 1.0));
}

impl Model {
    pub fn open(
        runtime: &Runtime,
        model: &Path,
        processor_only: bool,
        threads: usize,
    ) -> Result<Self, String> {
        let model_path = CString::new(model.to_string_lossy().into_owned())
            .map_err(|_| "the model path is not usable".to_string())?;
        let device = CString::new("cpu").map_err(|e| e.to_string())?;
        let api = runtime.api();
        let mut error: ErrorInfo = unsafe { mem::zeroed() };
        error.size = mem::size_of::<ErrorInfo>() as u32;
        let mut config: ContextConfig = unsafe { mem::zeroed() };
        config.size = mem::size_of::<ContextConfig>() as u32;
        let mut context: *mut Opaque = ptr::null_mut();
        let status = unsafe {
            (api.error_init)(&mut error);
            (api.context_config_init)(&mut config);
            config.model_path = model_path.as_ptr();
            if processor_only {
                config.device = device.as_ptr();
            }
            config.cpu_threads = i32::try_from(threads).unwrap_or(0);
            (api.context_create)(&config, &mut context, &mut error)
        };
        if status != STATUS_OK || context.is_null() {
            return Err(format!(
                "the model could not be loaded: {}",
                describe(&error, status)
            ));
        }
        let mut opened = Self {
            runtime: runtime.clone(),
            context,
            sources: Vec::new(),
            backend: String::new(),
        };
        let mut info: ModelInfo = unsafe { mem::zeroed() };
        info.size = mem::size_of::<ModelInfo>() as u32;
        let status = unsafe {
            (api.model_info_init)(&mut info);
            (api.model_info)(opened.context, &mut info, &mut error)
        };
        if status != STATUS_OK {
            return Err(describe(&error, status));
        }
        let count = (info.n_sources as usize).min(MAX_SOURCES);
        opened.sources = info.source_names[..count]
            .iter()
            .map(|p| text_of(*p))
            .collect();
        opened.backend = text_of(info.backend);
        Ok(opened)
    }

    pub fn separate(
        &mut self,
        samples: &[f32],
        sample_rate: u32,
        mut notify: &mut dyn FnMut(f32),
    ) -> Result<Vec<Vec<f32>>, String> {
        let frames = samples.len() / 2;
        let api = self.runtime.api();
        let mut error: ErrorInfo = unsafe { mem::zeroed() };
        error.size = mem::size_of::<ErrorInfo>() as u32;
        let mut request: Request = unsafe { mem::zeroed() };
        request.size = mem::size_of::<Request>() as u32;
        let mut result: Separation = unsafe { mem::zeroed() };
        result.size = mem::size_of::<Separation>() as u32;
        let status = unsafe {
            (api.error_init)(&mut error);
            (api.request_init)(&mut request);
            (api.result_init)(&mut result);
            request.input.size = mem::size_of::<AudioView>() as u32;
            (api.audio_view_init)(&mut request.input);
            request.input.samples = samples.as_ptr();
            request.input.n_samples = frames as u64;
            request.input.n_channels = 2;
            request.input.sample_rate = sample_rate;
            request.input.layout = INTERLEAVED;
            request.on_progress = Some(relay);
            request.callback_user = ptr::from_mut(&mut notify).cast();
            (api.separate)(self.context, &request, &mut result, &mut error)
        };
        if status != STATUS_OK {
            unsafe { (api.result_free)(&mut result) };
            return Err(describe(&error, status));
        }
        let usable = !result.samples.is_null()
            && result.n_sources as usize == self.sources.len()
            && result.n_channels == 2
            && result.n_samples as usize == frames;
        let parts = usable.then(|| {
            let all = unsafe {
                std::slice::from_raw_parts(result.samples, self.sources.len() * 2 * frames)
            };
            all.chunks_exact(frames.max(1) * 2)
                .map(|planes| {
                    let (left, right) = planes.split_at(frames);
                    left.iter().zip(right).flat_map(|(l, r)| [*l, *r]).collect()
                })
                .collect::<Vec<Vec<f32>>>()
        });
        unsafe { (api.result_free)(&mut result) };
        parts.ok_or_else(|| "the separation engine returned the wrong amount of sound".into())
    }
}

impl Drop for Model {
    fn drop(&mut self) {
        unsafe { (self.runtime.api().context_destroy)(self.context) };
    }
}
