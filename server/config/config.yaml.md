Servers:
  Public:
    CC:
      default:
        PublicName: default
        Deadline: 0
        WriteDeadline: 0
        ReadDeadline: 0
        DisableKeepAlive: false
        KeepAlivePeriod: 30000
        Linger: 0
        Delay: false
        ReadBuffer: 0
        WriteBuffer: 0

    CS:
      default:
        PublicName: default
        ReadTimeout: 0
        WriteTimeout: 0
        ReadHeaderTimeout: 10000
        IdleTimeout: 60000
        MaxHeaderBytes: 1048576
        DisableKeepAlives: false
        ShutdownConn: false
        DisableGeneralOptionsHandler: false
        TLS:
          RootCAs:
            - CertFile: /etc/ssl/cert.pem
              KeyFile: /etc/ssl/key.pem
          NextProtos: [h2, http/1.1]
          CipherSuites: []
          SessionTicketsDisabled: false
          DynamicRecordSizingDisabled: false
          MinVersion: 771        # TLS 1.2
          MaxVersion: 772        # TLS 1.3
          ClientCAs: []

  Listen:
    http-main:
      Status: true
      CC:
        PublicName: default
      CS:
        PublicName: default

Sites:
  Public:
    Header:
      default:
        PublicName: default
        Static:
          .html:
            Header:
              Cache-Control: ["public, max-age=3600"]
            PageExpired: 3600
        Dynamic: {}
        MIME:
          .js: application/javascript

    Session:
      default:
        PublicName: default
        Name: sid
        Expired: 1200
        Size: 64
        Salt: ""

    Plugin:
      RPC:
        default:
          PublicName: default
          Status: true
          Addr: 127.0.0.1:8000
          LocalAddr: ""
          Timeout: 5000
          KeepAlive: 30000
          FallbackDelay: 300
          IdeConn: 10
          Path: /rpc
          MaxConn: 100
      HTTP:
        default:
          PublicName: default
          Status: true
          Addr: ""
          LocalAddr: ""
          Timeout: 5000
          KeepAlive: 30000
          FallbackDelay: 300
          IdeConn: 100
          ProxyURL: ""
          Host: ""
          Scheme: http
          TLS:
            ServerName: ""
            InsecureSkipVerify: false
            NextProtos: [h2, http/1.1]
            CipherSuites: []
            ClientSessionCache: 64
            CurvePreferences: []
            RootCAs: []
          TLSHandshakeTimeout: 10000
          DisableKeepAlives: false
          DisableCompression: false
          MaxIdleConnsPerHost: 32
          MaxConnsPerHost: 0
          IdleConnTimeout: 90000
          ResponseHeaderTimeout: 0
          ExpectContinueTimeout: 1000
          ProxyConnectHeader: { X-Custom: ["1", "2"], X-Trace: "abc" }
          MaxResponseHeaderBytes: 0
          ReadBufferSize: 0
          WriteBufferSize: 0
          ForceAttemptHTTP2: true

    Forward:
      default:
        PublicName: default
        List:
          - Status: true
            Path: [/api/*]
            ExcludePath: [/api/health]
            RePath: /v1$1
            RedirectCode: 0
            End: false
            Proxy: default

    Proxy:
      default:
        PublicName: default
        Addr: ""
        Scheme: http
        Protocols: ["空 = http1+http2","http1", "http2", "h2c", "http3"]
        ProxyURL: ""
        LocalAddr: ""
        DialTimeout: 10000
        DataTimeout: 300000
        HalfCloseTimeout: 30000
        KeepAlive: 30000
        FallbackDelay: 300
        TLS:
          ServerName: ""
          InsecureSkipVerify: false
          NextProtos: [h2, http/1.1]
          CipherSuites: []
          ClientSessionCache: 64
          CurvePreferences: []
          RootCAs: []
        TLSHandshakeTimeout: 10000
        DisableKeepAlives: false
        DisableCompression: false
        MaxIdleConns: 100
        MaxIdleConnsPerHost: 32
        MaxConnsPerHost: 0
        IdleConnTimeout: 90000
        ResponseHeaderTimeout: 0
        ExpectContinueTimeout: 1000
        MaxResponseHeaderBytes: 0
        ReadBufferSize: 0
        WriteBufferSize: 0
        ForceAttemptHTTP2: true
        HostMode: "preserve|target，默认 target"
        XForwardedEnable: false
        ErrorPageEnabled: false
        MaxBodySize: 0
        ProxyConnectHeader: { X-Custom: ["1", "2"], X-Trace: "abc" }

    Dynamic:
      default:
        PublicName: default
        Ext: [.md, .gohtml]
        Cache: true
        CacheParseTimeout: 60
        CacheStaticFileDir: /var/cache/site
        CacheStaticTimeout: 300

    Connect:
      Status: false
      Proxy: default
      Allow:
        - "*:443"
        - "*.example.com:443"
        - "10.0.0.0/8"
      Deny:
        - "169.254.169.254:80"

  Site:
    - Status: true
      Name: example
      Identity: site-example
      Host: [example.com, www.example.com]

      Forward:
        api:
          PublicName: default
          List:
            - Status: true
              Path: [/api/*]
              ExcludePath: []
              RePath: ""
              RedirectCode: 0
              End: true
              Proxy: backend

      Proxy:
        backend:
          PublicName: ""
          Addr: 127.0.0.1:8080
          Host: www.xx.com:8080
          Scheme: http
          Protocols: [http1]
          ProxyURL: ""
          LocalAddr: ""
          DialTimeout: 5000
          DataTimeout: 60000
          HalfCloseTimeout: 30000
          KeepAlive: 30000
          FallbackDelay: 300
          TLS: null
          TLSHandshakeTimeout: 10000
          DisableKeepAlives: false
          DisableCompression: false
          MaxIdleConns: 64
          MaxIdleConnsPerHost: 16
          MaxConnsPerHost: 0
          IdleConnTimeout: 60000
          ResponseHeaderTimeout: 0
          ExpectContinueTimeout: 1000
          MaxResponseHeaderBytes: 0
          ReadBufferSize: 0
          WriteBufferSize: 0
          ForceAttemptHTTP2: false
          HostMode: preserve
          XForwardedEnable: true
          ErrorPageEnabled: true
          MaxBodySize: 10485760
          ProxyConnectHeader: { X-Custom: ["1", "2"], X-Trace: "abc" }

      Plugin:
        RPC: {}
        HTTP:
          weather:
            PublicName: default
            Status: true
            Addr: https://api.weather.example.com
            ProxyURL: http://user:pass@proxy.local:8080
            TLS:
              ServerName: api.weather.example.com
              InsecureSkipVerify: false
              NextProtos: [h2, http/1.1]
              CipherSuites: []
              ClientSessionCache: 64
              CurvePreferences: []
              RootCAs: [/etc/ssl/custom-ca.pem]

      Directory:
        Root: /var/www/example
        Virtual: [/static/, /upload/]

      IndexFile: [index.html, index.htm]

      Dynamic:
        PublicName: default
        Ext: [.md]
        Cache: true
        CacheParseTimeout: 60
        CacheStaticFileDir: /var/cache/example
        CacheStaticTimeout: 300

      Header:
        PublicName: default
        Static:
          .css:
            Header:
              Cache-Control: ["public, max-age=86400"]
            PageExpired: 86400
        Dynamic: {}
        MIME:
          .webp: image/webp

      Log:
        Level: 0
        Directory: /var/log/example

      ErrorPage:
        "404": /404.html
        "500": /500.html

      Session:
        PublicName: default
        Name: sid
        Expired: 1200
        Size: 64
        Salt: some-random-salt