FROM nvidia/cuda:12.8.1-devel-ubuntu24.04 AS build
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git cmake g++ make && rm -rf /var/lib/apt/lists/*
RUN git clone -q --depth 1 --branch v0.1.8 --recurse-submodules --shallow-submodules https://github.com/betweentwomidnights/stems.cpp /src/stems
RUN cmake -S /src/stems -B /src/stems/build -DCMAKE_BUILD_TYPE=Release -DSTEMS_CUDA=ON -DSTEMS_BUILD_TOOLS=OFF -DGGML_BACKEND_DL=ON -DGGML_CPU_ALL_VARIANTS=ON -DGGML_NATIVE=OFF -DGGML_CUDA_NCCL=OFF "-DCMAKE_CUDA_ARCHITECTURES=75;86;89" && cmake --build /src/stems/build -j "$(nproc)"
RUN mkdir -p /out/stems && find /src/stems/build -name 'libstems*.so*' -exec cp -P {} /out/stems/ \; && cp -P /usr/local/cuda/lib64/libcudart.so.12* /usr/local/cuda/lib64/libcublas.so.12* /usr/local/cuda/lib64/libcublasLt.so.12* /out/stems/

FROM ubuntu:24.04 AS models
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
RUN mkdir -p /opt/models \
 && curl -fsSL -o /opt/models/six.gguf https://huggingface.co/thepatch/htdemucs-GGUF/resolve/2108da44a1102a16b96046977fd4c079435a072c/htdemucs_6s-27M-v1.0-F16.gguf \
 && curl -fsSL -o /opt/models/drums.gguf https://huggingface.co/thepatch/mdx23c-drumsep-GGUF/resolve/5207fee9baa013128807f1eb298d9608c286d09d/mdx23c_drumsep-0.1B-v1.0-F32.gguf \
 && curl -fsSL -o /opt/models/vocals.gguf https://huggingface.co/thepatch/mel-band-roformer-kim-GGUF/resolve/c94578e0fc8b280270cdb47e7e4822d6c76e1331/mel_band_roformer_kim-0.2B-v1.0-F16.gguf \
 && printf '%s  %s\n' \
    37f766646feb272ab022d83f054f0d395f7326915b3edd72535adb7c432aba13 /opt/models/six.gguf \
    0b6bce6ca5d52ae300e31f457e12595f11fbde81d5d2b65bb96813f6e0fd51dd /opt/models/drums.gguf \
    096e097b66367654c9b909979a55cf873a7a4d784f4599d4754ff420492ee139 /opt/models/vocals.gguf \
  | sha256sum -c

FROM ubuntu:24.04
ENV DEBIAN_FRONTEND=noninteractive NVIDIA_DRIVER_CAPABILITIES=compute,utility NVIDIA_VISIBLE_DEVICES=all LD_LIBRARY_PATH=/opt/stems
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates flac libasound2t64 libgomp1 && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/stems /opt/stems
COPY --from=models /opt/models /opt/models
COPY pm-engine /opt/pm/pm-engine
RUN chmod 755 /opt/pm/pm-engine && mkdir -p /work && ! ldd /opt/stems/libstems.so /opt/stems/libstems-ggml-cuda.so | grep "not found" | grep -v "libcuda.so.1"
WORKDIR /work
